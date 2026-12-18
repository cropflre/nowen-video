import { LibraryContentTab, LibraryContentTabs } from '@/components/library/LibraryContentTabs'
import DirectoryToolsButton from '@/components/jav/DirectoryToolsButton'
import { lazy, Suspense, useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { libraryApi, mediaApi, streamApi } from '@/api'
import { useToast } from '@/components/Toast'
import { useServerProfileStore } from '@/stores/serverProfile'
import type { Library, Media, MixedItem, Series } from '@/types'
import MediaCard from '@/components/MediaCard'
import LibraryCollectionsPanel from '@/components/media/LibraryCollectionsPanel'
import MediaGenreTags from '@/components/media/MediaGenreTags'
import { LibraryFilterChip as FilterChip, LibraryFilterGroup as FilterGroup } from '@/components/library/LibraryFilterGroups'
import LibraryBrowseToolbar, {
  LIBRARY_DEFAULT_PAGE_SIZE, LIBRARY_DEFAULT_SORT, LIBRARY_PAGE_SIZES,
  parseLibraryPageSize, parseLibrarySort, parseLibraryViewMode, type LibraryViewMode,
} from '@/components/library/LibraryBrowseToolbar'
import Pagination from '@/components/Pagination'
import { useAuthStore } from '@/stores/auth'
import { useJavTranslatePrefsStore } from '@/stores/javTranslatePrefs'
import {
  Building2,
  Calendar,
  ChevronRight,
  Layers,
  Users,
  Film,
  Globe,
  Play,
  Star,
  Tag as TagIcon,
  Tv,
  X,
} from 'lucide-react'
import { Button, EmptyState, Surface, Tag } from '@/components/design-system'
import { MediaArtwork, MediaGrid as SharedMediaGrid } from '@/ui'
import { parseMediaGenres } from '@/utils/format'
import { getMediaDetailTitles } from '@/utils/mediaDetailTitle'
import { useTranslation } from '@/i18n'
import { parseMixedMediaSort } from '@/utils/mediaYearSort'
import { rememberLibraryVisit } from '@/utils/recentLibraries'

const JavLibraryView = lazy(() => import('@/components/jav/JavLibraryView'))

const catalogTabs = [
  { key: 'works', label: '作品', icon: Layers },
  { key: 'idols', label: '演员', icon: Users },
  { key: 'studios', label: '片商', icon: Building2 },
  { key: 'series', label: '系列', icon: Tv },
] as const

const YEAR_RANGES = [
  { label: '全部', min: 0, max: 0 },
  { label: '2024-2026', min: 2024, max: 2026 },
  { label: '2020-2023', min: 2020, max: 2023 },
  { label: '2010-2019', min: 2010, max: 2019 },
  { label: '2000-2009', min: 2000, max: 2009 },
  { label: '更早', min: 0, max: 1999 },
]

const RATING_OPTIONS = [
  { label: '不限', value: 0 },
  { label: '≥6分', value: 6 },
  { label: '≥7分', value: 7 },
  { label: '≥8分', value: 8 },
  { label: '≥9分', value: 9 },
]

type LibraryViewTab = 'all' | 'series' | 'collections'

export default function LibraryPage() {
  const { id } = useParams<{ id: string }>()
  return id ? <LibraryContent key={id} id={id} /> : null
}

function LibraryContent({ id }: { id: string }) {
  const { locale, t } = useTranslation()
  const userId = useAuthStore((state) => state.user?.id || '')
  const childMode = useAuthStore((state) => Boolean(state.user?.child_mode))
  const isAdmin = useAuthStore((state) => state.user?.role === 'admin' && !state.user.child_mode)
  const [searchParams, setSearchParams] = useSearchParams()
  const toast = useToast()
  const adultScraperCap = useServerProfileStore((s) => s.capability('adult_scraper'))
  const [currentLibrary, setCurrentLibrary] = useState<Library | null>(null)
  const [libraryLoaded, setLibraryLoaded] = useState(false)

  const page = parseInt(searchParams.get('page') || '1', 10) || 1
  const size = parseLibraryPageSize(searchParams.get('limit'))
  const requestedLibraryTab = searchParams.get('tab')
  const collectionsActive = !childMode && requestedLibraryTab === 'collections'
  const viewTab: LibraryViewTab = collectionsActive ? 'collections' : requestedLibraryTab === 'series' ? 'series' : 'all'
  const viewMode = parseLibraryViewMode(searchParams.get('view'))
  const searchQuery = searchParams.get('q') || ''
  const sortValue = parseLibrarySort(searchParams.get('sort'))
  const serverSort = useMemo(() => parseMixedMediaSort(sortValue), [sortValue])
  const selectedGenres = useMemo(() => {
    const genres = searchParams.get('genres') || searchParams.get('genre') || ''
    return genres.split(',').map((value) => value.trim()).filter(Boolean)
  }, [searchParams])
  const selectedCountry = searchParams.get('country') || ''
  const yearRange = useMemo<{ min: number; max: number }>(() => ({
    min: parseInt(searchParams.get('year_min') || '0', 10) || 0,
    max: parseInt(searchParams.get('year_max') || '0', 10) || 0,
  }), [searchParams])
  const minRating = parseInt(searchParams.get('rating') || '0', 10) || 0

  const [mixedItems, setMixedItems] = useState<MixedItem[]>([])
  const [facets, setFacets] = useState<{ genres: string[]; countries: string[]; total: number; series_count: number } | null>(null)
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [directoryRevision, setDirectoryRevision] = useState(0)
  const refreshDirectory = useCallback(() => setDirectoryRevision((value) => value + 1), [])
  const [showFilters, setShowFilters] = useState(false)

  const updateUrl = useCallback((changes: Record<string, string | null>) => {
    const next = new URLSearchParams(searchParams)
    for (const [key, value] of Object.entries(changes)) {
      if (value === null) next.delete(key)
      else next.set(key, value)
    }
    if ('genres' in changes) next.delete('genre')
    if (!('page' in changes)) next.delete('page')
    setSearchParams(next, { replace: true })
  }, [searchParams, setSearchParams])

  const setPage = useCallback((newPage: number) => updateUrl({ page: newPage <= 1 ? null : String(newPage) }), [updateUrl])
  const setSize = useCallback((newSize: number) => updateUrl({ limit: newSize === LIBRARY_DEFAULT_PAGE_SIZE ? null : String(newSize), page: null }), [updateUrl])
  const setViewTab = useCallback((nextTab: LibraryViewTab) => {
    if (nextTab === 'collections') {
      if (collectionsActive) return
      setSearchParams(previous => {
        const next = new URLSearchParams(previous)
        next.set('tab', 'collections')
        next.delete('page')
        return next
      })
      return
    }
    updateUrl({ tab: nextTab === 'all' ? null : nextTab, page: null })
  }, [collectionsActive, setSearchParams, updateUrl])
  const setViewMode = useCallback((nextMode: LibraryViewMode) => updateUrl({ view: nextMode === 'grid' ? null : nextMode }), [updateUrl])

  const clearAllFilters = useCallback(() => {
    updateUrl({ q: null, genres: null, genre: null, country: null, year_min: null, year_max: null, rating: null })
  }, [updateUrl])

  const toggleGenre = useCallback((genre: string) => {
    const next = selectedGenres.includes(genre) ? selectedGenres.filter((value) => value !== genre) : [...selectedGenres, genre]
    updateUrl({ genres: next.length > 0 ? next.join(',') : null })
  }, [selectedGenres, updateUrl])

  useEffect(() => {
    if (!id) return
    let cancelled = false
    libraryApi.list()
      .then((res) => {
        if (cancelled) return
        const found = (res.data.data || []).find((lib) => lib.id === id) || null
        setCurrentLibrary(found)
      })
      .catch(() => {
        if (!cancelled) setCurrentLibrary(null)
      })
      .finally(() => { if (!cancelled) setLibraryLoaded(true) })
    return () => { cancelled = true }
  }, [id, directoryRevision])

  useEffect(() => {
    if (currentLibrary?.id === id) rememberLibraryVisit(userId, id)
  }, [currentLibrary?.id, id, userId])

  const isJavLibrary = currentLibrary?.content_mode === 'jav' && adultScraperCap.available
  const translateRevision = useJavTranslatePrefsStore((state) => state.revision)
  const requestedTab = searchParams.get('jav_tab')
  const showCatalog = !collectionsActive && isJavLibrary && searchParams.get('jav_view') !== 'files' &&
    (searchParams.get('jav_view') === 'works' || Boolean(requestedTab))
  const catalogTab = catalogTabs.find((tab) => tab.key === requestedTab)?.key ?? 'works'

  const switchCatalog = (tab?: typeof catalogTab) => {
    // Both views accept q, but pagination, sort keys and facet values have different meanings.
    const next = new URLSearchParams()
    if (searchQuery) next.set('q', searchQuery)
    if (tab) {
      next.set('jav_view', 'works')
      if (tab !== 'works') next.set('jav_tab', tab)
    }
    setSearchParams(next)
  }

  const genresQuery = selectedGenres.join(',')
  const isSeriesTab = viewTab === 'series'
  useEffect(() => {
    if (showCatalog || collectionsActive) return
    let cancelled = false
    setLoading(true)
    void mediaApi.listMixed({
      library_id: id, page: Math.max(1, page), size, ...serverSort,
      type: isSeriesTab ? 'series' : undefined,
      q: searchQuery.trim() || undefined,
      genres: genresQuery || undefined,
      country: selectedCountry || undefined,
      year_from: yearRange.min || undefined,
      year_to: yearRange.max || undefined,
      min_rating: minRating || undefined,
      facets: 1,
    }).then(({ data }) => {
      if (cancelled) return
      setMixedItems(data.data || [])
      setTotal(data.total || 0)
      setFacets(data.facets || null)
    }).catch(() => {
      if (!cancelled) toast.error('加载媒体库内容失败')
    }).finally(() => {
      if (!cancelled) setLoading(false)
    })
    return () => { cancelled = true }
  }, [id, page, size, toast, showCatalog, collectionsActive, directoryRevision, translateRevision, serverSort, isSeriesTab, searchQuery, genresQuery, selectedCountry, yearRange.min, yearRange.max, minRating])

  const allGenres = facets?.genres ?? []
  const allCountries = facets?.countries ?? []
  const pagedMixed = mixedItems
  const pagedSeries = mixedItems.flatMap(item => item.type === 'series' && item.series ? [item.series] : [])
  const activeFilterCount = [selectedGenres.length > 0, selectedCountry !== '', yearRange.min > 0 || yearRange.max > 0, minRating > 0].filter(Boolean).length
  const hasLocalFilter = Boolean(searchQuery) || activeFilterCount > 0
  const resultCount = total
  const totalPages = Math.ceil(resultCount / size)
  const seriesCount = facets?.series_count ?? pagedSeries.length
  const hasSeries = seriesCount > 0 || isSeriesTab

  useEffect(() => {
    if (showCatalog || collectionsActive || loading || page <= 1 || totalPages <= 0 || page <= totalPages) return
    updateUrl({ page: totalPages > 1 ? String(totalPages) : null })
  }, [page, totalPages, updateUrl, showCatalog, collectionsActive, loading])

  const navigation = (
    <>
      <div className="flex min-w-0 items-center gap-2">
        <Link to="/library" className="shrink-0 text-sm text-[var(--nv-text-secondary)] hover:underline">{t('nav.libraryHub')}</Link>
        <ChevronRight size={14} aria-hidden="true" className="shrink-0 text-[var(--nv-text-tertiary)]" />
        <h1 className="min-w-0 truncate text-lg font-semibold text-[var(--nv-text-primary)]">{currentLibrary?.name || t('nav.libraryHub')}</h1>
      </div>
      <LibraryContentTabs className="nv-library-type-tabs" label="媒体库内容类型">
        <LibraryContentTab
          active={!showCatalog && viewTab === 'all'}
          onClick={() => showCatalog ? switchCatalog() : setViewTab('all')}
          icon={<Film size={14} />}
          label="全部内容"
          count={facets?.total ?? currentLibrary?.media_count}
        />
        {hasSeries && !isJavLibrary && <LibraryContentTab active={viewTab === 'series'} onClick={() => setViewTab('series')} icon={<Tv size={14} />} label="剧集合集" count={seriesCount} />}
        {!childMode && currentLibrary?.id === id && (
          <LibraryContentTab active={collectionsActive} onClick={() => setViewTab('collections')} icon={<Layers size={14} />} label="系列合集" />
        )}
        {isJavLibrary && catalogTabs.map(({ key, label, icon: Icon }) => (
          <LibraryContentTab key={key} active={showCatalog && catalogTab === key}
            onClick={() => switchCatalog(key)} icon={<Icon size={14} />} label={label} />
        ))}
        {isJavLibrary && isAdmin && currentLibrary?.id === id && <DirectoryToolsButton key={id} library={currentLibrary} onComplete={refreshDirectory} />}
      </LibraryContentTabs>
    </>
  )

  if (collectionsActive) {
    return (
      <div className="nv-section-stack">
        {navigation}
        {currentLibrary?.id === id
          ? <LibraryCollectionsPanel libraryId={id} />
          : libraryLoaded ? <EmptyState icon={<Layers size={24} />} title="无法打开此媒体库" description="媒体库不存在，或当前账号无权访问。" /> : <LibrarySkeleton viewMode="grid" />}
      </div>
    )
  }

  if (showCatalog) {
    return (
      <div className="nv-section-stack">
        {navigation}
        <Suspense fallback={<LibrarySkeleton viewMode="grid" />}>
          <JavLibraryView key={directoryRevision} libraryId={id} activeTab={catalogTab} />
        </Suspense>
      </div>
    )
  }

  return (
    <div className="nv-section-stack">
      {navigation}

      <LibraryBrowseToolbar
        search={searchQuery} searchLabel="筛选此媒体库" onSearch={(q) => updateUrl({ q: q || null })}
        sort={sortValue} onSort={(sort) => updateUrl({ sort: sort === LIBRARY_DEFAULT_SORT ? null : sort })}
        view={viewMode} onView={setViewMode}
        filtersOpen={showFilters} filterCount={activeFilterCount} filterPanelId="library-filter-panel"
        onToggleFilters={() => setShowFilters((value) => !value)}
      />

      {showFilters && (
        <Surface variant="glass" id="library-filter-panel" className="space-y-2.5 p-3 sm:p-4">
          {allGenres.length > 0 && <FilterGroup icon={<TagIcon size={12} />} label="类型" count={selectedGenres.length}>{allGenres.map((genre) => <FilterChip key={genre} selected={selectedGenres.includes(genre)} onClick={() => toggleGenre(genre)}>{genre}</FilterChip>)}</FilterGroup>}
          {allCountries.length > 0 && <FilterGroup icon={<Globe size={12} />} label="地区"><FilterChip selected={!selectedCountry} onClick={() => updateUrl({ country: null })}>全部</FilterChip>{allCountries.map((country) => <FilterChip key={country} selected={selectedCountry === country} onClick={() => updateUrl({ country: selectedCountry === country ? null : country })}>{country}</FilterChip>)}</FilterGroup>}
          <FilterGroup icon={<Calendar size={12} />} label="年份">{YEAR_RANGES.map((range) => <FilterChip key={range.label} selected={yearRange.min === range.min && yearRange.max === range.max} onClick={() => updateUrl({ year_min: range.min > 0 ? String(range.min) : null, year_max: range.max > 0 ? String(range.max) : null })}>{range.label}</FilterChip>)}</FilterGroup>
          <FilterGroup icon={<Star size={12} />} label="最低评分">{RATING_OPTIONS.map((option) => <FilterChip key={option.value} selected={minRating === option.value} onClick={() => updateUrl({ rating: option.value > 0 ? String(option.value) : null })}>{option.label}</FilterChip>)}</FilterGroup>
          {activeFilterCount > 0 && <div className="flex justify-end border-t border-[var(--nv-border-subtle)] pt-2.5"><Button type="button" variant="ghost" size="sm" onClick={clearAllFilters}><X size={13} />清除所有筛选</Button></div>}
        </Surface>
      )}

      {selectedGenres.length > 0 && (
        <div className="nv-browser-selected-tags" aria-label="已选类型标签">
          {selectedGenres.map((genre) => (
            <Tag key={genre} tone="brand">
              <span>{genre}</span>
              <button type="button" onClick={() => toggleGenre(genre)} className="nv-browser-tag-remove" aria-label={`移除 ${genre} 标签`}><X size={12} aria-hidden="true" /></button>
            </Tag>
          ))}
        </div>
      )}
      {hasLocalFilter && <div className="flex flex-wrap items-center gap-2 text-xs text-[var(--nv-text-tertiary)]" aria-live="polite"><span>找到 <strong className="font-semibold text-[var(--nv-text-secondary)]">{resultCount}</strong> 个结果</span><Button type="button" variant="ghost" size="sm" onClick={clearAllFilters}>清除</Button></div>}

      {loading ? (
        <LibrarySkeleton viewMode={viewMode} />
      ) : viewTab === 'all' ? (
        pagedMixed.length === 0 ? (
          <EmptyState icon={<Film size={24} />} title={hasLocalFilter ? '没有找到匹配的内容' : '此媒体库暂无内容'} description={hasLocalFilter ? '尝试调整筛选条件或使用其他关键词。' : '扫描媒体文件后，内容会显示在这里。'} action={hasLocalFilter ? <Button variant="secondary" size="sm" onClick={clearAllFilters}>清除所有筛选</Button> : undefined} />
        ) : viewMode === 'grid' ? (
          <SharedMediaGrid>{pagedMixed.map((item) => item.type === 'series' && item.series ? <MediaCard key={`s-${item.series.id}`} series={item.series} displayTitle={getMediaDetailTitles(item.series, locale).title} /> : item.media ? <MediaCard key={`m-${item.media.id}`} media={item.media} displayTitle={getMediaDetailTitles(item.media, locale).title} /> : null)}</SharedMediaGrid>
        ) : viewMode === 'list' ? (
          <div className="divide-y divide-[var(--nv-border-subtle)] border-y border-[var(--nv-border-subtle)]">{pagedMixed.map((item) => <LibraryListItem key={item.type === 'series' ? `s-${item.series?.id}` : `m-${item.media?.id}`} item={item} />)}</div>
        ) : (
          <SharedMediaGrid variant="poster">{pagedMixed.map((item) => <LibraryPosterItem key={item.type === 'series' ? `s-${item.series?.id}` : `m-${item.media?.id}`} item={item} />)}</SharedMediaGrid>
        )
      ) : pagedSeries.length === 0 ? (
        <EmptyState icon={<Tv size={24} />} title={hasLocalFilter ? '没有找到匹配的剧集' : '此媒体库暂无剧集合集'} description={hasLocalFilter ? '尝试调整筛选条件或使用其他关键词。' : '识别到剧集后，合集会显示在这里。'} action={hasLocalFilter ? <Button variant="secondary" size="sm" onClick={clearAllFilters}>清除所有筛选</Button> : undefined} />
      ) : viewMode === 'grid' ? (
        <SharedMediaGrid>{pagedSeries.map((series) => <MediaCard key={series.id} series={series} displayTitle={getMediaDetailTitles(series, locale).title} />)}</SharedMediaGrid>
      ) : viewMode === 'list' ? (
        <div className="divide-y divide-[var(--nv-border-subtle)] border-y border-[var(--nv-border-subtle)]">{pagedSeries.map((series) => <LibraryListItem key={series.id} series={series} />)}</div>
      ) : (
        <SharedMediaGrid variant="poster">{pagedSeries.map((series) => <LibraryPosterItem key={series.id} series={series} />)}</SharedMediaGrid>
      )}

      <Pagination page={page} totalPages={totalPages} total={resultCount} pageSize={size} pageSizeOptions={LIBRARY_PAGE_SIZES} onPageChange={setPage} onPageSizeChange={setSize} />
    </div>
  )
}

function LibrarySkeleton({ viewMode }: { viewMode: LibraryViewMode }) {
  const list = viewMode === 'list'
  if (list) {
    return (
      <div className="divide-y divide-[var(--nv-border-subtle)] border-y border-[var(--nv-border-subtle)]" aria-busy="true" aria-label="正在加载媒体库">
        {Array.from({ length: 8 }).map((_, index) => (
          <div key={index} className="flex items-center gap-3 py-2.5">
            <div className="skeleton h-16 w-11 shrink-0 rounded-[9px]" />
            <div className="flex-1 space-y-2"><div className="skeleton h-3 w-3/4" /><div className="skeleton h-2.5 w-1/2" /></div>
          </div>
        ))}
      </div>
    )
  }

  return (
    <SharedMediaGrid variant={viewMode === 'poster' ? 'poster' : 'standard'} aria-busy="true" aria-label="正在加载媒体库">
      {Array.from({ length: 12 }).map((_, index) => (
        <div key={index}>
          <div className="skeleton aspect-[2/3] rounded-[var(--nv-radius-card)]" />
          <div className="skeleton mt-2 h-3 w-3/4" />
          {viewMode !== 'poster' && <div className="skeleton mt-1.5 h-2.5 w-1/2" />}
        </div>
      ))}
    </SharedMediaGrid>
  )
}

function formatDuration(seconds: number) {
  if (!seconds) return ''
  const hours = Math.floor(seconds / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  return hours > 0 ? `${hours}h ${minutes}m` : `${minutes}m`
}

function LibraryListItem({ item, series: seriesProp }: { item?: MixedItem; series?: Series }) {
  const { locale } = useTranslation()
  const isSeries = Boolean(seriesProp) || item?.type === 'series'
  const series = seriesProp || (item?.type === 'series' ? item.series : undefined)
  const media = isSeries ? undefined : item?.media
  const titleMetadata = series ?? media
  const title = titleMetadata ? getMediaDetailTitles(titleMetadata, locale).title : ''
  const year = series?.year || media?.year || 0
  const rating = series?.rating || media?.rating || 0
  const genres = series?.genres || media?.genres || ''
  const country = series?.country || media?.country || ''
  const overview = series?.overview || media?.overview || ''
  const duration = media?.duration || 0
  const genreList = parseMediaGenres(genres)
  const linkTo = series ? `/series/${series.id}` : media?.series_id ? `/series/${media.series_id}` : `/media/${media?.id}`
  const posterUrl = series ? streamApi.getSeriesPosterUrl(series.id) : media?.series_id ? streamApi.getSeriesPosterUrl(media.series_id) : streamApi.getPosterUrl(media?.id || '')
  const hasPoster = series ? !!series.poster_path : media?.series_id ? !!media.series?.poster_path || !!media.poster_path : !!media?.poster_path

  return (
    <article className="nv-browser-result-row">
      <MediaArtwork
        src={hasPoster ? posterUrl : null}
        alt=""
        ratio="poster"
        className="h-16 w-11 shrink-0 rounded-[9px]"
        fallback={isSeries ? <Tv size={15} aria-hidden="true" /> : <Film size={15} aria-hidden="true" />}
      />
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-2">
          <h3 className="min-w-0 truncate text-xs font-medium text-[var(--nv-text-primary)]"><Link to={linkTo} className="nv-browser-row-link" title={title}>{title}</Link></h3>
          {isSeries && <Tag className="shrink-0">剧集</Tag>}
        </div>
        <div className="mt-1 flex flex-wrap items-center gap-x-2 text-[10px] text-[var(--nv-text-tertiary)]">{year > 0 && <span>{year}</span>}{country && <span>{country}</span>}{duration > 0 && <span>{formatDuration(duration)}</span>}{series && <span>{series.season_count} 季 · {series.episode_count} 集</span>}</div>
        <MediaGenreTags genres={genreList} />
        {overview && <p className="mt-1 line-clamp-1 text-[10px] text-[var(--nv-text-tertiary)]">{overview}</p>}
      </div>
      {rating > 0 && <Tag tone="rating" className="shrink-0"><Star size={10} fill="currentColor" />{rating.toFixed(1)}</Tag>}
    </article>
  )
}

function LibraryPosterItem({ item, series: seriesProp }: { item?: MixedItem; series?: Series }) {
  const { locale } = useTranslation()
  const isSeries = Boolean(seriesProp) || item?.type === 'series'
  const series = seriesProp || (item?.type === 'series' ? item.series : undefined)
  const media: Media | undefined = isSeries ? undefined : item?.media
  const titleMetadata = series ?? media
  const title = titleMetadata ? getMediaDetailTitles(titleMetadata, locale).title : ''
  const rating = series?.rating || media?.rating || 0
  const linkTo = series ? `/series/${series.id}` : media?.series_id ? `/series/${media.series_id}` : `/media/${media?.id}`
  const posterUrl = series ? streamApi.getSeriesPosterUrl(series.id) : media?.series_id ? streamApi.getSeriesPosterUrl(media.series_id) : streamApi.getPosterUrl(media?.id || '')
  const hasPoster = series ? !!series.poster_path : media?.series_id ? !!media.series?.poster_path || !!media.poster_path : !!media?.poster_path

  return (
    <Link to={linkTo} className="nv-browse-poster-card block min-w-0" aria-label={title}>
      <MediaArtwork
        src={hasPoster ? posterUrl : null}
        alt=""
        ratio="poster"
        className="nv-browser-poster-artwork"
        fallback={isSeries ? <Tv size={22} aria-hidden="true" /> : <Film size={22} aria-hidden="true" />}
      >
        <div className="nv-browser-poster-overlay absolute inset-0 z-20 grid place-items-center bg-black/20" aria-hidden="true">
          <span className="grid h-8 w-8 place-items-center rounded-full bg-[var(--nv-action-primary)] text-[var(--nv-text-on-brand)]"><Play size={12} fill="currentColor" /></span>
        </div>
        {rating > 0 && <Tag tone="quality" className="absolute left-1.5 top-1.5 z-30"><Star size={9} fill="currentColor" />{rating.toFixed(1)}</Tag>}
        {isSeries && <Tag tone="quality" className="absolute bottom-1.5 right-1.5 z-30">剧集</Tag>}
      </MediaArtwork>
      <p className="mt-1.5 truncate text-[11px] font-medium text-[var(--nv-text-primary)]">{title}</p>
    </Link>
  )
}
