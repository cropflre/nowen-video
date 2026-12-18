import { LibraryContentTab, LibraryContentTabs } from '@/components/library/LibraryContentTabs'
import { useAuthStore } from '@/stores/auth'
import { useSettingsModalStore } from '@/stores/settingsModal'
import { useState, useEffect, useCallback, useMemo, useRef } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { mediaApi, libraryApi, streamApi } from '@/api'
import { useToast } from '@/components/Toast'
import { useWebSocket, WS_EVENTS } from '@/hooks/useWebSocket'
import { usePageCache, invalidatePageCachePrefix } from '@/hooks/usePageCache'
import { usePosterVersion } from '@/stores/mediaRefresh'
import type { MixedItem, Library } from '@/types'
import MediaCard from '@/components/MediaCard'
import BrowseCollectionsPanel from '@/components/media/BrowseCollectionsPanel'
import LibraryBrowseToolbar, {
  LIBRARY_DEFAULT_PAGE_SIZE, LIBRARY_DEFAULT_SORT, LIBRARY_PAGE_SIZES,
  parseLibraryPageSize, parseLibrarySort, parseLibraryViewMode, type LibraryViewMode as ViewMode,
} from '@/components/library/LibraryBrowseToolbar'
import { LibraryFilterChip as FilterChip, LibraryFilterGroup as FilterGroup } from '@/components/library/LibraryFilterGroups'
import MediaGenreTags from '@/components/media/MediaGenreTags'
import Pagination from '@/components/Pagination'
import { Button, EmptyState, Select, Surface, Tag as SemanticTag } from '@/components/design-system'
import { MediaArtwork, MediaGrid } from '@/ui'
import { parseMediaGenres } from '@/utils/format'
import { parseMixedMediaSort } from '@/utils/mediaYearSort'
import { getMediaDetailTitles } from '@/utils/mediaDetailTitle'
import { useTranslation } from '@/i18n'
import {
  X,
  FolderOpen,
  Film,
  Tv,
  Star,
  Calendar,
  Globe,
  Tag as TagIcon,
  Layers,
  Play,
} from 'lucide-react'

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

interface BrowseData {
  scopeKey: string
  mixedItems: MixedItem[]
  totalCount: number
  facets?: { genres: string[]; countries: string[] } | null
}

const getItemDisplayTitle = (item: MixedItem, locale: string) => {
  const metadata = item.type === 'series' ? item.series : item.media
  return metadata ? getMediaDetailTitles(metadata, locale).title : ''
}
function hasItemPoster(item: MixedItem): boolean {
  if (item.type === 'series') return !!item.series?.poster_path
  const media = item.media
  if (!media) return false
  if (media.series_id) return !!media.series?.poster_path || !!media.poster_path
  return !!media.poster_path
}

function getItemPosterUrl(item: MixedItem, version: number): string {
  if (item.type === 'series' && item.series) return streamApi.getSeriesPosterUrl(item.series.id, version)
  if (item.media?.series_id) return streamApi.getSeriesPosterUrl(item.media.series_id, version)
  return streamApi.getPosterUrl(item.media?.id || '', version)
}

export default function BrowsePage() {
  const { locale, t } = useTranslation()
  const [searchParams, setSearchParams] = useSearchParams()
  const toast = useToast()
  const isAdmin = useAuthStore((state) => state.user?.role === 'admin')
  const { on, off } = useWebSocket()
  const refreshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const child = useAuthStore((state) => Boolean(state.user?.child_mode))
  const { data: libraries = [], refetch: refetchLibraries } = usePageCache<Library[]>(
    `browse:libraries:${child ? 'child' : 'standard'}`,
    async () => (await libraryApi.list()).data.data ?? [],
    { ttl: 0, keepStaleOnError: false },
  )
  const libraryNames = useMemo(() => new Map(libraries.map((library) => [library.id, library.name])), [libraries])
  const sourceLabel = (item: MixedItem) => {
    const id = item.type === 'series' ? item.series?.library_id : item.media?.library_id
    const name = id ? libraryNames.get(id) : undefined
    return name ? t('browse.sourceName', { name }) : undefined
  }

  const page = Math.max(1, parseInt(searchParams.get('page') || '1', 10) || 1)
  const size = parseLibraryPageSize(searchParams.get('size'))
  const searchQuery = searchParams.get('q') || ''
  const selectedLibrary = searchParams.get('lib') || ''
  const requestedType = searchParams.get('type')
  const collectionsActive = requestedType === 'collection' && !child
  const mediaType = requestedType === 'movie' || requestedType === 'series' ? requestedType : ''
  const selectedGenres = useMemo(() => {
    const genres = searchParams.get('genres')
    return genres ? genres.split(',').filter(Boolean) : []
  }, [searchParams])
  const selectedCountry = searchParams.get('country') || ''
  const yearRange = useMemo<{ min: number; max: number }>(() => ({
    min: parseInt(searchParams.get('year_min') || '0', 10) || 0,
    max: parseInt(searchParams.get('year_max') || '0', 10) || 0,
  }), [searchParams])
  const minRating = parseInt(searchParams.get('rating') || '0', 10) || 0
  const sortValue = parseLibrarySort(searchParams.get('sort'))
  const viewMode = parseLibraryViewMode(searchParams.get('view'))
  const [showFilters, setShowFilters] = useState(false)
  const [searchInput, setSearchInput] = useState(searchQuery)

  const updateUrl = useCallback((changes: Record<string, string | null>, resetPage = true) => {
    setSearchParams(previous => {
      const next = new URLSearchParams(previous)
      for (const [key, value] of Object.entries(changes)) {
        if (value === null) next.delete(key)
        else next.set(key, value)
      }
      if (resetPage && !('page' in changes)) next.delete('page')
      return next
    }, { replace: true })
  }, [setSearchParams])

  const setPage = useCallback((newPage: number) => updateUrl({ page: newPage <= 1 ? null : String(newPage) }), [updateUrl])
  const setPageSize = useCallback((newSize: number) => updateUrl({ size: newSize === LIBRARY_DEFAULT_PAGE_SIZE ? null : String(newSize) }), [updateUrl])

  useEffect(() => {
    const refresh = () => { void refetchLibraries(true) }
    on(WS_EVENTS.LIBRARY_UPDATED, refresh)
    on(WS_EVENTS.LIBRARY_DELETED, refresh)
    return () => {
      off(WS_EVENTS.LIBRARY_UPDATED, refresh)
      off(WS_EVENTS.LIBRARY_DELETED, refresh)
    }
  }, [on, off, refetchLibraries])

  useEffect(() => { setSearchInput(searchQuery) }, [searchQuery])

  const serverSort = useMemo(() => parseMixedMediaSort(sortValue), [sortValue])
  const genresQuery = selectedGenres.join(',')
  const browseKey = collectionsActive ? null : 'browse:scoped:' + JSON.stringify([
    child, selectedLibrary, page, size, mediaType, searchQuery.trim(), genresQuery,
    selectedCountry, yearRange.min, yearRange.max, minRating, serverSort.sort, serverSort.order,
  ])

  const { data: rawBrowseData, loading, error: browseError, refetch } = usePageCache<BrowseData>(
    browseKey,
    async () => {
      if (!browseKey) throw new Error('Missing browse scope')
      const { data } = await mediaApi.listMixed({
        page, size, library_id: selectedLibrary || undefined, type: mediaType || undefined,
        q: searchQuery.trim() || undefined, genres: genresQuery || undefined, country: selectedCountry || undefined,
        year_from: yearRange.min || undefined, year_to: yearRange.max || undefined,
        min_rating: minRating || undefined, ...serverSort, facets: 1,
      })
      return { scopeKey: browseKey, mixedItems: data.data || [], totalCount: data.total || 0, facets: data.facets }
    },
    { ttl: 20_000, keepStaleOnError: false },
  )
  const browseData = rawBrowseData?.scopeKey === browseKey ? rawBrowseData : undefined
  const pagedItems = browseData?.mixedItems ?? []
  const resultCount = browseData?.totalCount ?? 0
  const totalPages = Math.ceil(resultCount / size)

  // Keep the last good facet set while changing filters in the same scope.
  // A different account or library must wait for its own authorized response.
  const owner = useAuthStore(state => state.user?.id)
  const facetScope = JSON.stringify([owner, child, selectedLibrary])
  const [stickyFacets, setStickyFacets] = useState<{ scope: string; genres: string[]; countries: string[] } | null>(null)
  useEffect(() => {
    if (browseData?.facets) setStickyFacets({ scope: facetScope, ...browseData.facets })
  }, [browseData, facetScope])
  const scopeFacets = browseData?.facets || (stickyFacets?.scope === facetScope ? stickyFacets : null)
  const allGenres = [...new Set([...(scopeFacets?.genres || []), ...selectedGenres])]
  const allCountries = [...new Set([...(scopeFacets?.countries || []), ...(selectedCountry ? [selectedCountry] : [])])]

  useEffect(() => {
    if (!collectionsActive && !loading && resultCount > 0 && page > totalPages) setPage(totalPages)
  }, [collectionsActive, loading, resultCount, page, totalPages, setPage])

  const toastRef = useRef(toast)
  useEffect(() => { toastRef.current = toast }, [toast])

  useEffect(() => {
    const query = searchInput.trim()
    if (collectionsActive || query === searchQuery) return
    const timer = setTimeout(() => updateUrl({ q: query || null }), 220)
    return () => clearTimeout(timer)
  }, [collectionsActive, searchInput, searchQuery, updateUrl])

  const hasDataRef = useRef(false)
  useEffect(() => { if (browseData) hasDataRef.current = true }, [browseData])
  useEffect(() => {
    if (!collectionsActive && !loading && !browseData && hasDataRef.current) toastRef.current.error('加载影视库内容失败')
  }, [collectionsActive, loading, browseData])

  useEffect(() => {
    let lastProgressRefreshAt = 0
    let progressTimer: ReturnType<typeof setTimeout> | null = null

    const doRefresh = () => {
      invalidatePageCachePrefix('browse:')
      void refetch(true)
    }

    const debouncedRefresh = () => {
      if (progressTimer) {
        clearTimeout(progressTimer)
        progressTimer = null
      }
      if (refreshTimerRef.current) clearTimeout(refreshTimerRef.current)
      refreshTimerRef.current = setTimeout(doRefresh, 800)
    }

    // 两阶段快扫期间按节流窗口实时刷新：首批入库后 300ms 内即可上屏，之后每 2.5s 增量刷新一次
    const handleScanProgress = () => {
      const now = Date.now()
      const elapsed = now - lastProgressRefreshAt
      if (lastProgressRefreshAt === 0 || elapsed >= 2500) {
        if (progressTimer) return
        const delay = lastProgressRefreshAt === 0 ? 300 : 200
        progressTimer = setTimeout(() => {
          progressTimer = null
          lastProgressRefreshAt = Date.now()
          doRefresh()
        }, delay)
      }
    }

    on(WS_EVENTS.SCAN_PROGRESS, handleScanProgress)
    on(WS_EVENTS.SCAN_COMPLETED, debouncedRefresh)
    on(WS_EVENTS.SCRAPE_COMPLETED, debouncedRefresh)
    on(WS_EVENTS.LIBRARY_UPDATED, debouncedRefresh)
    return () => {
      off(WS_EVENTS.SCAN_PROGRESS, handleScanProgress)
      off(WS_EVENTS.SCAN_COMPLETED, debouncedRefresh)
      off(WS_EVENTS.SCRAPE_COMPLETED, debouncedRefresh)
      off(WS_EVENTS.LIBRARY_UPDATED, debouncedRefresh)
      if (progressTimer) clearTimeout(progressTimer)
      if (refreshTimerRef.current) clearTimeout(refreshTimerRef.current)
    }
  }, [on, off, refetch])

  const activeFilterCount = [selectedGenres.length > 0, selectedCountry !== '', yearRange.min > 0 || yearRange.max > 0, minRating > 0].filter(Boolean).length

  const clearFilters = () => updateUrl({ genres: null, country: null, year_min: null, year_max: null, rating: null })

  const resetSearch = () => {
    setSearchInput('')
    updateUrl({ q: null, lib: null, genres: null, country: null, year_min: null, year_max: null, rating: null })
  }

  const toggleGenre = (genre: string) => {
    const next = selectedGenres.includes(genre) ? selectedGenres.filter((value) => value !== genre) : [...selectedGenres, genre]
    updateUrl({ genres: next.length > 0 ? next.join(',') : null })
  }

  const hasSearchOrFilters = !!selectedLibrary || !!searchQuery || activeFilterCount > 0
  const showLibraryScope = libraries.length > 0 || Boolean(selectedLibrary)

  const libraryPicker = showLibraryScope ? (
    <Select value={selectedLibrary} onChange={(event) => updateUrl({ lib: event.target.value || null, cpage: null })}
      aria-label={t('browse.sourceLibrary')} className="nv-browser-scope">
      <option value="">{t('browse.allLibraries')}</option>
      {selectedLibrary && !libraryNames.has(selectedLibrary) && (
        <option value={selectedLibrary}>{t('browse.unavailableLibrary')}</option>
      )}
      {libraries.map((library) => <option key={library.id} value={library.id}>{library.name}</option>)}
    </Select>
  ) : null
  const typeTabs = (
    <LibraryContentTabs className="nv-browse-type-tabs" label="媒体类型">
      {[
        { key: '' as const, label: '全部', icon: Layers },
        { key: 'movie' as const, label: '电影', icon: Film },
        { key: 'series' as const, label: '剧集', icon: Tv },
        ...(!child ? [{ key: 'collection' as const, label: t('browse.collections'), icon: FolderOpen }] : []),
      ].map(({ key, label, icon: Icon }) => {
        const selected = (collectionsActive ? 'collection' : mediaType) === key
        return (
          <LibraryContentTab
            key={key || 'all'}
            active={selected}
            icon={<Icon size={14} />}
            label={label}
            onClick={() => { if (!selected) updateUrl({ type: key || null, cpage: null }) }}
          />
        )
      })}
    </LibraryContentTabs>
  )

  return (
    <div className="nv-section-stack">
      {typeTabs}
      {collectionsActive ? (
        <BrowseCollectionsPanel libraryId={selectedLibrary} libraryPicker={libraryPicker} libraryNames={libraryNames} />
      ) : (
        <section className="space-y-4" aria-label={t('browse.mediaResults')}>
        <LibraryBrowseToolbar
          search={searchInput} searchLabel="搜索片名" onSearch={setSearchInput}
          sort={sortValue} onSort={(next) => updateUrl({ sort: next === LIBRARY_DEFAULT_SORT ? null : next })}
          view={viewMode} onView={(next) => updateUrl({ view: next === 'grid' ? null : next }, false)}
          filtersOpen={showFilters} filterCount={activeFilterCount} filterPanelId="browse-filter-panel"
          onToggleFilters={() => setShowFilters((value) => !value)} scopePicker={libraryPicker}
        />

        {showFilters && (
          <Surface variant="glass" id="browse-filter-panel" className="space-y-2.5 p-3 sm:p-4">
            {allGenres.length > 0 && (
              <FilterGroup icon={<TagIcon size={12} />} label="类型" count={selectedGenres.length}>
                {allGenres.map((genre) => <FilterChip key={genre} selected={selectedGenres.includes(genre)} onClick={() => toggleGenre(genre)}>{genre}</FilterChip>)}
              </FilterGroup>
            )}
            {allCountries.length > 0 && (
              <FilterGroup icon={<Globe size={12} />} label="地区">
                <FilterChip selected={!selectedCountry} onClick={() => updateUrl({ country: null })}>全部</FilterChip>
                {allCountries.map((country) => <FilterChip key={country} selected={selectedCountry === country} onClick={() => updateUrl({ country: selectedCountry === country ? null : country })}>{country}</FilterChip>)}
              </FilterGroup>
            )}
            <FilterGroup icon={<Calendar size={12} />} label="年份">
              {YEAR_RANGES.map((range) => (
                <FilterChip key={range.label} selected={yearRange.min === range.min && yearRange.max === range.max} onClick={() => updateUrl({ year_min: range.min > 0 ? String(range.min) : null, year_max: range.max > 0 ? String(range.max) : null })}>{range.label}</FilterChip>
              ))}
            </FilterGroup>
            <FilterGroup icon={<Star size={12} />} label="最低评分">
                {RATING_OPTIONS.map((option) => <FilterChip key={option.value} selected={minRating === option.value} onClick={() => updateUrl({ rating: option.value > 0 ? String(option.value) : null })}>{option.label}</FilterChip>)}
            </FilterGroup>
            {activeFilterCount > 0 && (
              <div className="flex items-center justify-end border-t border-[var(--nv-border-subtle)] pt-2.5">
                <Button type="button" variant="ghost" size="sm" onClick={clearFilters}><X size={13} />{t('browse.collectionClearFilters')}</Button>
              </div>
            )}
          </Surface>
        )}

        {activeFilterCount > 0 && (
          <div className="nv-browser-selected-tags" aria-label="已选筛选条件">
            {[
              ...selectedGenres.map(genre => ({ label: genre, remove: () => toggleGenre(genre), key: 'genre:' + genre, action: `移除 ${genre} 标签` })),
              ...(selectedCountry ? [{ label: selectedCountry, remove: () => updateUrl({ country: null }), key: 'country', action: '清除地区筛选' }] : []),
              ...(yearRange.min > 0 || yearRange.max > 0 ? [{ label: YEAR_RANGES.find(range => range.min === yearRange.min && range.max === yearRange.max)?.label || [yearRange.min || '', yearRange.max || ''].join('–'), remove: () => updateUrl({ year_min: null, year_max: null }), key: 'year', action: '清除年份筛选' }] : []),
              ...(minRating > 0 ? [{ label: `≥${minRating}分`, remove: () => updateUrl({ rating: null }), key: 'rating', action: '清除评分筛选' }] : []),
            ].map(({ label, remove, key, action }) => (
              <SemanticTag key={key} tone="brand">
                <span>{label}</span>
                <button type="button" onClick={remove} aria-label={action} className="nv-browser-tag-remove"><X size={12} aria-hidden="true" /></button>
              </SemanticTag>
            ))}
          </div>
        )}

        {!loading && !browseError && (
          <p className="text-xs text-[var(--nv-text-secondary)]" aria-live="polite">{t('browse.mediaCount', { count: resultCount })}</p>
        )}

        {browseError && !browseData ? (
          <EmptyState title="暂时无法加载影片" description="请重试，或稍后再来看看。" action={<Button onClick={() => { void refetch() }}>重试</Button>} />
        ) : loading ? (
          <BrowseSkeleton viewMode={viewMode} />
        ) : pagedItems.length === 0 ? (
          <EmptyState
            icon={<Film size={24} aria-hidden="true" />}
            title={hasSearchOrFilters ? '没有找到匹配的内容' : '影视库暂无内容'}
            description={hasSearchOrFilters ? '尝试调整筛选条件或使用其他关键词。' : isAdmin ? '添加影片文件夹，或查看现有文件夹的整理进度。' : '请联系家里的管理员添加影片，或确认你可以观看的内容范围。'}
            action={hasSearchOrFilters ? <Button type="button" variant="secondary" size="sm" onClick={resetSearch}>{t('browse.resetMediaSearch')}</Button> : isAdmin ? <Button type="button" variant="primary" onClick={() => useSettingsModalStore.getState().openSettings('library')}>管理影片文件夹</Button> : undefined}
          />
        ) : viewMode === 'grid' ? (
          <MediaGrid>
            {pagedItems.map((item) => item.type === 'series' && item.series
              ? <MediaCard key={`s-${item.series.id}`} series={item.series} displayTitle={getItemDisplayTitle(item, locale)} eyebrow={sourceLabel(item)} />
              : item.media ? <MediaCard key={`m-${item.media.id}`} media={item.media} displayTitle={getItemDisplayTitle(item, locale)} eyebrow={sourceLabel(item)} /> : null)}
          </MediaGrid>
        ) : viewMode === 'list' ? (
          <div className="nv-browse-list divide-y divide-[var(--nv-border-subtle)] border-y border-[var(--nv-border-subtle)]">
            {pagedItems.map((item) => <BrowseListItem source={sourceLabel(item)} title={getItemDisplayTitle(item, locale)} key={item.type === 'series' ? `s-${item.series?.id}` : `m-${item.media?.id}`} item={item} />)}
          </div>
        ) : (
          <MediaGrid variant="poster">
            {pagedItems.map((item) => <PosterWallItem source={sourceLabel(item)} title={getItemDisplayTitle(item, locale)} key={item.type === 'series' ? `s-${item.series?.id}` : `m-${item.media?.id}`} item={item} />)}
          </MediaGrid>
        )}

        <Pagination page={page} totalPages={totalPages} total={resultCount} pageSize={size} pageSizeOptions={LIBRARY_PAGE_SIZES} onPageSizeChange={setPageSize} onPageChange={setPage} />
        </section>
      )}
    </div>
  )
}

function BrowseSkeleton({ viewMode }: { viewMode: ViewMode }) {
  const list = viewMode === 'list'
  if (list) {
    return (
      <div className="divide-y divide-[var(--nv-border-subtle)] border-y border-[var(--nv-border-subtle)]" aria-busy="true" aria-label="正在加载影片">
        {Array.from({ length: 8 }).map((_, index) => (
          <div key={index} className="flex items-center gap-3 py-2.5">
            <div className="skeleton h-16 w-11 shrink-0 rounded-[var(--nv-radius-control)]" />
            <div className="flex-1 space-y-2"><div className="skeleton h-3 w-3/4" /><div className="skeleton h-2.5 w-1/2" /></div>
          </div>
        ))}
      </div>
    )
  }

  return (
    <MediaGrid variant={viewMode === 'poster' ? 'poster' : 'standard'} aria-busy="true" aria-label="正在加载影片">
      {Array.from({ length: 12 }).map((_, index) => (
        <div key={index}>
          <div className="skeleton aspect-[2/3] rounded-[var(--nv-radius-card)]" />
          <div className="skeleton mt-2 h-3 w-3/4" />
          {viewMode !== 'poster' && <div className="skeleton mt-1.5 h-2.5 w-1/2" />}
        </div>
      ))}
    </MediaGrid>
  )
}

function BrowseListItem({ item, title, source }: { item: MixedItem; title: string; source?: string }) {
  const posterVersion = usePosterVersion()
  const isSeries = item.type === 'series'
  const media = isSeries ? undefined : item.media
  const series = isSeries ? item.series : undefined
  const year = series?.year || media?.year || 0
  const rating = series?.rating || media?.rating || 0
  const genres = series?.genres || media?.genres || ''
  const country = series?.country || media?.country || ''
  const overview = series?.overview || media?.overview || ''
  const duration = media?.duration || 0
  const genreList = parseMediaGenres(genres)
  const linkTo = series ? `/series/${series.id}` : media?.series_id ? `/series/${media.series_id}` : `/media/${media?.id}`
  const posterUrl = getItemPosterUrl(item, posterVersion)
  const hasPoster = hasItemPoster(item)
  const durationLabel = duration ? `${Math.floor(duration / 3600) ? `${Math.floor(duration / 3600)}h ` : ''}${Math.floor((duration % 3600) / 60)}m` : ''

  return (
    <article className="nv-browser-result-row">
      <MediaArtwork
        src={hasPoster ? posterUrl : null}
        alt=""
        ratio="poster"
        className="h-16 w-11 shrink-0 !rounded-[9px]"
        fallback={isSeries ? <Tv size={15} aria-hidden="true" /> : <Film size={15} aria-hidden="true" />}
      />
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-2">
          <h3 className="min-w-0 truncate text-xs font-medium text-[var(--nv-text-primary)]"><Link to={linkTo} className="nv-browser-row-link" title={title}>{title}</Link></h3>
          {isSeries && <SemanticTag className="shrink-0">剧集</SemanticTag>}
        </div>
        <div className="mt-1 flex flex-wrap items-center gap-x-2 text-[10px] text-[var(--nv-text-tertiary)]">
          {source && <span className="max-w-full truncate" title={source}>{source}</span>}
          {year > 0 && <span>{year}</span>}{country && <span>{country}</span>}{durationLabel && <span>{durationLabel}</span>}{isSeries && series && <span>{series.season_count} 季 · {series.episode_count} 集</span>}
        </div>
        <MediaGenreTags genres={genreList} />
        {overview && <p className="mt-1 line-clamp-1 text-[10px] text-[var(--nv-text-tertiary)]">{overview}</p>}
      </div>
      {rating > 0 && <SemanticTag tone="rating" className="shrink-0"><Star size={10} fill="currentColor" />{rating.toFixed(1)}</SemanticTag>}
    </article>
  )
}

function PosterWallItem({ item, title, source }: { item: MixedItem; title: string; source?: string }) {
  const posterVersion = usePosterVersion()
  const isSeries = item.type === 'series'
  const media = isSeries ? undefined : item.media
  const series = isSeries ? item.series : undefined
  const rating = series?.rating || media?.rating || 0
  const linkTo = series ? `/series/${series.id}` : media?.series_id ? `/series/${media.series_id}` : `/media/${media?.id}`
  const posterUrl = getItemPosterUrl(item, posterVersion)
  const hasPoster = hasItemPoster(item)

  return (
    <Link to={linkTo} className="nv-browse-poster-card group block min-w-0" aria-label={title}>
      <MediaArtwork
        src={hasPoster ? posterUrl : null}
        alt=""
        ratio="poster"
        className="nv-browser-poster-artwork"
        fallback={(
          <div className="flex flex-col items-center justify-center gap-2 text-[var(--nv-text-tertiary)]">
            {isSeries ? <Tv size={22} aria-hidden="true" /> : <Film size={22} aria-hidden="true" />}
            <span className="text-[9px]">暂无海报</span>
          </div>
        )}
      >
        <div className="nv-browser-poster-overlay absolute inset-0 z-10 grid place-items-center bg-[var(--nv-bg-overlay)]" aria-hidden="true">
          <span className="grid h-8 w-8 place-items-center rounded-full bg-[var(--nv-action-primary)] text-[var(--nv-text-on-brand)]"><Play size={12} fill="currentColor" /></span>
        </div>
        {rating > 0 && <SemanticTag tone="quality" className="absolute left-1.5 top-1.5 z-20"><Star size={9} fill="currentColor" />{rating.toFixed(1)}</SemanticTag>}
        {isSeries && <SemanticTag tone="quality" className="absolute bottom-1.5 right-1.5 z-20">剧集</SemanticTag>}
      </MediaArtwork>
      <p className="mt-1.5 truncate text-[11px] font-medium text-[var(--nv-text-primary)]">{title}</p>
      {source && <p className="mt-0.5 truncate text-[10px] text-[var(--nv-text-secondary)]" title={source}>{source}</p>}
    </Link>
  )
}
