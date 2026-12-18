import { useAuthStore } from '@/stores/auth'
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { aiApi, mediaApi, personApi, streamApi } from '@/api'
import { useToast } from '@/components/Toast'
import type { MixedItem, Person, SearchIntent } from '@/types'
import MediaGrid from '@/components/MediaGrid'
import Pagination from '@/components/Pagination'
import LibraryBrowseToolbar from '@/components/library/LibraryBrowseToolbar'
import { LibraryFilterChip as FilterChip, LibraryFilterGroup as FilterRow } from '@/components/library/LibraryFilterGroups'
import { Button, EmptyState, Surface, Tag } from '@/components/design-system'
import {
  ArrowUpDown,
  Calendar,
  Film,
  Search as SearchIcon,
  Sparkles,
  Star,
  User,
  X,
} from 'lucide-react'
import { useTranslation } from '@/i18n'

const SORT_OPTIONS = [
  { value: 'relevance', labelKey: 'search.sortRelevance' },
  { value: 'rating_desc', labelKey: 'search.sortRatingDesc' },
  { value: 'year_desc', labelKey: 'search.sortYearDesc' },
  { value: 'year_asc', labelKey: 'search.sortYearAsc' },
  { value: 'title_asc', labelKey: 'search.sortTitleAsc' },
] as const

const YEAR_RANGES = [
  { labelKey: 'search.yearAll', min: 0, max: 0 },
  { labelKey: '', min: 2024, max: 2026 },
  { labelKey: '', min: 2020, max: 2023 },
  { labelKey: '', min: 2010, max: 2019 },
  { labelKey: '', min: 2000, max: 2009 },
  { labelKey: 'search.yearEarlier', min: 0, max: 1999 },
]


type SearchType = '' | 'movie' | 'series'
type SearchSort = typeof SORT_OPTIONS[number]['value']

type EffectiveSearch = {
  query: string
  type?: 'movie' | 'series'
  genre?: string
  yearMin?: number
  yearMax?: number
  minRating: number
  sort: SearchSort
}

function normalizeIntentType(value?: string): 'movie' | 'series' | undefined {
  const normalized = (value || '').trim().toLowerCase()
  if (normalized === 'movie') return 'movie'
  if (normalized === 'episode' || normalized === 'series' || normalized === 'tv' || normalized === 'tvshow') return 'series'
  return undefined
}

function normalizeIntentSort(value?: string): SearchSort {
  return SORT_OPTIONS.some((option) => option.value === value) ? value as SearchSort : 'relevance'
}

export default function SearchPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const toast = useToast()
  const toastRef = useRef(toast)
  const { t } = useTranslation()
  const userId = useAuthStore((state) => state.user?.id)

  useEffect(() => { toastRef.current = toast }, [toast])

  const query = (searchParams.get('q') || '').trim()
  const page = Math.max(1, parseInt(searchParams.get('page') || '1', 10) || 1)
  const rawSize = parseInt(searchParams.get('size') || '30', 10) || 30
  const size = rawSize > 0 && rawSize <= 100 ? rawSize : 30
  const typeParam = searchParams.get('type')
  const filterType: SearchType = typeParam === 'movie' || typeParam === 'series' ? typeParam : ''
  const sortParam = searchParams.get('sort')
  const sortBy: SearchSort = SORT_OPTIONS.some((option) => option.value === sortParam) ? sortParam as SearchSort : 'relevance'
  const yearRange = {
    min: Math.max(0, parseInt(searchParams.get('year_min') || '0', 10) || 0),
    max: Math.max(0, parseInt(searchParams.get('year_max') || '0', 10) || 0),
  }
  const parsedRating = Number(searchParams.get('rating') || 0)
  const minRating = Number.isFinite(parsedRating) && parsedRating >= 0 && parsedRating <= 10 ? parsedRating : 0

  const [draftQuery, setDraftQuery] = useState(query)
  const [results, setResults] = useState<MixedItem[]>([])
  const [people, setPeople] = useState<Person[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [searchError, setSearchError] = useState(false)
  const [searchAttempt, setSearchAttempt] = useState(0)
  const [showFilters, setShowFilters] = useState(false)
  const [aiState, setAiState] = useState<{ sourceQuery: string; intent: SearchIntent } | null>(null)
  const [aiLoadingQuery, setAiLoadingQuery] = useState<string | null>(null)
  const aiRequestRef = useRef(0)
  const searchInputRef = useRef<HTMLInputElement>(null)

  const updateUrl = useCallback((changes: Record<string, string | null>, resetPage = true) => {
    setSearchParams((currentParams) => {
      const params = new URLSearchParams(currentParams)
      for (const [key, value] of Object.entries(changes)) {
        if (value === null || value === '') params.delete(key)
        else params.set(key, value)
      }
      if (resetPage) params.delete('page')
      return params
    }, { replace: true })
  }, [setSearchParams])

  const setPage = useCallback((newPage: number) => {
    setSearchParams((currentParams) => {
      const params = new URLSearchParams(currentParams)
      if (newPage <= 1) params.delete('page')
      else params.set('page', String(newPage))
      return params
    }, { replace: true })
  }, [setSearchParams])

  const setSize = useCallback((newSize: number) => {
    setSearchParams((currentParams) => {
      const params = new URLSearchParams(currentParams)
      if (newSize === 30) params.delete('size')
      else params.set('size', String(newSize))
      params.delete('page')
      return params
    }, { replace: true })
  }, [setSearchParams])

  useEffect(() => {
    setDraftQuery(query)
  }, [query])

  useEffect(() => {
    const handleShortcut = (event: KeyboardEvent) => {
      if (event.key !== '/' || event.metaKey || event.ctrlKey || event.altKey) return
      const target = event.target as HTMLElement | null
      if (target?.closest('input, textarea, select, [contenteditable="true"]')) return
      event.preventDefault()
      searchInputRef.current?.focus()
    }
    window.addEventListener('keydown', handleShortcut)
    return () => window.removeEventListener('keydown', handleShortcut)
  }, [])

  const submitSearch = (event: FormEvent) => {
    event.preventDefault()
    const nextQuery = draftQuery.trim()
    updateUrl({ q: nextQuery || null })
  }

  const clearSearch = () => {
    setDraftQuery('')
    updateUrl({ q: null })
    searchInputRef.current?.focus()
  }

  const filterCount = [filterType !== '', sortBy !== 'relevance', yearRange.min > 0 || yearRange.max > 0, minRating > 0].filter(Boolean).length
  const hasActiveFilters = filterCount > 0
  const validAiIntent = aiState?.sourceQuery === query && aiState.intent.parsed ? aiState.intent : null
  const aiLoading = aiLoadingQuery === query

  useEffect(() => {
    const requestId = ++aiRequestRef.current
    setAiState(null)

    if (!query || Array.from(query).length <= 4) {
      setAiLoadingQuery(null)
      return
    }

    setAiLoadingQuery(query)
    aiApi.smartSearch(query)
      .then((response) => {
        if (aiRequestRef.current !== requestId) return
        const intent = response.data.data
        setAiState(intent.parsed ? { sourceQuery: query, intent } : null)
      })
      .catch(() => {
        if (aiRequestRef.current === requestId) setAiState(null)
      })
      .finally(() => {
        if (aiRequestRef.current === requestId) setAiLoadingQuery(null)
      })

    return () => {
      if (aiRequestRef.current === requestId) aiRequestRef.current += 1
    }
  }, [query])

  const effectiveSearch = useMemo<EffectiveSearch>(() => {
    const useAiStructure = !!validAiIntent && !hasActiveFilters
    const aiQuery = validAiIntent?.query?.trim()
    return {
      query: (useAiStructure ? aiQuery : undefined) || query,
      type: filterType || (useAiStructure ? normalizeIntentType(validAiIntent?.media_type) : undefined),
      genre: useAiStructure ? validAiIntent?.genre?.trim() || undefined : undefined,
      yearMin: yearRange.min || (useAiStructure && validAiIntent?.year_min ? validAiIntent.year_min : undefined),
      yearMax: yearRange.max || (useAiStructure && validAiIntent?.year_max ? validAiIntent.year_max : undefined),
      minRating: minRating || (useAiStructure && validAiIntent?.min_rating ? validAiIntent.min_rating : 0),
      sort: sortBy !== 'relevance' ? sortBy : (useAiStructure ? normalizeIntentSort(validAiIntent?.sort_by) : 'relevance'),
    }
  }, [filterType, hasActiveFilters, minRating, query, sortBy, validAiIntent, yearRange.max, yearRange.min])

  useEffect(() => {
    let active = true
    setPeople([])
    if (query && page === 1 && effectiveSearch.query) {
      void personApi.search(effectiveSearch.query, 10).then(({ data }) => {
        if (active) setPeople(data.data || [])
      }).catch(() => {})
    }
    return () => { active = false }
  }, [query, page, effectiveSearch.query, userId])

  useEffect(() => {
    const controller = new AbortController()
    setSearchError(false)
    setResults([])
    setTotal(0)
    if (!query || !effectiveSearch.query) {
      setLoading(false)
      return () => controller.abort()
    }

    setLoading(true)
    const mode = effectiveSearch.sort
    const sort = mode === 'relevance' ? 'relevance' : mode.startsWith('year') ? 'year' : mode.startsWith('title') ? 'title' : 'rating'
    void mediaApi.listMixed({
      q: effectiveSearch.query, page, size, sort,
      order: mode.endsWith('_asc') ? 'asc' : 'desc',
      type: effectiveSearch.type, genre: effectiveSearch.genre,
      year_from: effectiveSearch.yearMin, year_to: effectiveSearch.yearMax,
      min_rating: effectiveSearch.minRating || undefined,
    }, controller.signal).then(({ data }) => {
      if (controller.signal.aborted) return
      setResults(data.data || [])
      setTotal(data.total || 0)
    }).catch(() => {
      if (!controller.signal.aborted) setSearchError(true)
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false)
    })
    return () => controller.abort()
  }, [effectiveSearch, page, query, size, searchAttempt, userId])

  const totalPages = Math.max(1, Math.ceil(total / size))
  useEffect(() => {
    if (!loading && total > 0 && page > totalPages) setPage(totalPages)
  }, [loading, page, setPage, total, totalPages])

  const clearFilters = () => {
    updateUrl({ type: null, sort: null, year_min: null, year_max: null, rating: null })
  }

  const searched = query.length > 0
  const hasAnyResults = total > 0 || people.length > 0
  const draftChanged = draftQuery.trim() !== query
  const resultSummary = draftChanged && draftQuery.trim()
    ? `按 Enter 或点击搜索，查找“${draftQuery.trim()}”`
    : loading
      ? '正在搜索…'
      : searched
        ? `“${query}” · ${total} 个影视结果${people.length > 0 && page === 1 ? ` · ${people.length} 位人物` : ''}`
        : '搜索标题、原名、番号、题材、剧集或演职人员。'

  return (
    <div className="nv-section-stack nv-library-page nv-search-page">
      <LibraryBrowseToolbar
        search={draftQuery} onSearch={setDraftQuery} onSubmit={submitSearch}
        searchInputRef={searchInputRef} searchLabel="搜索媒体库"
        searchPlaceholder="搜索片名、原名、番号、剧集或演员"
        filtersOpen={showFilters} filterCount={filterCount} filterPanelId="search-filter-panel"
        onToggleFilters={() => setShowFilters(value => !value)}
        searchAction={draftQuery.length > 0 ? (
          <Button type="button" variant="ghost" iconOnly className="nv-search-clear" onClick={clearSearch} aria-label="清空搜索">
            <X size={14} aria-hidden="true" />
          </Button>
        ) : <kbd className="nv-search-shortcut" aria-hidden="true">/</kbd>}
        submitAction={(
          <Button type="submit" variant="secondary" size="sm" disabled={!draftQuery.trim()} aria-busy={loading || undefined}>
            <SearchIcon size={14} aria-hidden="true" />搜索
          </Button>
        )}
      />
      <div className="nv-search-workspace-summary" aria-live="polite">
        <span className="nv-search-summary-text">{resultSummary}</span>
        {searched && !loading && hasAnyResults && (
          <span className="nv-search-result-context">第 {page} / {totalPages} 页</span>
        )}
      </div>

      {showFilters && (
        <Surface variant="glass" id="search-filter-panel" className="space-y-2.5 p-3 sm:p-4">
          <FilterRow icon={<Film size={13} aria-hidden="true" />} label={t('search.type')}>
            {[
              { value: '' as SearchType, label: t('search.typeAll') },
              { value: 'movie' as SearchType, label: t('search.typeMovie') },
              { value: 'series' as SearchType, label: t('search.typeEpisode') },
            ].map((option) => (
              <FilterChip key={option.value} selected={filterType === option.value} onClick={() => updateUrl({ type: option.value || null })}>
                {option.label}
              </FilterChip>
            ))}
          </FilterRow>

          <FilterRow icon={<Calendar size={13} aria-hidden="true" />} label={t('search.year')}>
            {YEAR_RANGES.map((range) => (
              <FilterChip
                key={range.labelKey || `${range.min}-${range.max}`}
                selected={yearRange.min === range.min && yearRange.max === range.max}
                onClick={() => updateUrl({
                  year_min: range.min > 0 ? String(range.min) : null,
                  year_max: range.max > 0 ? String(range.max) : null,
                })}
              >
                {range.labelKey ? t(range.labelKey) : `${range.min}-${range.max}`}
              </FilterChip>
            ))}
          </FilterRow>

          <FilterRow icon={<Star size={13} aria-hidden="true" />} label={t('search.minRating')}>
            {[0, 6, 7, 8, 9].map((rating) => (
              <FilterChip key={rating} selected={minRating === rating} onClick={() => updateUrl({ rating: rating > 0 ? String(rating) : null })}>
                {rating === 0 ? t('search.ratingAll') : `≥${rating}分`}
              </FilterChip>
            ))}
          </FilterRow>

          <FilterRow icon={<ArrowUpDown size={13} aria-hidden="true" />} label={t('search.sort')}>
            {SORT_OPTIONS.map((option) => (
              <FilterChip key={option.value} selected={sortBy === option.value} onClick={() => updateUrl({ sort: option.value === 'relevance' ? null : option.value })}>
                {t(option.labelKey)}
              </FilterChip>
            ))}
          </FilterRow>

          {hasActiveFilters && (
            <div className="flex justify-end border-t border-[var(--nv-border-subtle)] pt-2.5">
              <Button type="button" variant="ghost" size="sm" onClick={clearFilters}>
                <X size={14} aria-hidden="true" />{t('search.clearFilters')}
              </Button>
            </div>
          )}
        </Surface>
      )}

      {(validAiIntent || aiLoading) && (
        <div className="nv-search-ai-row flex flex-wrap items-center gap-2 text-xs text-[var(--nv-text-tertiary)]">
          {validAiIntent && (
            <Tag tone="brand">
              <Sparkles size={11} aria-hidden="true" />
              {t('search.aiUnderstand')}: “{validAiIntent.query}”
              {validAiIntent.genre && ` · ${validAiIntent.genre}`}
              {validAiIntent.min_rating ? ` · ≥${validAiIntent.min_rating}分` : ''}
            </Tag>
          )}
          {aiLoading && <Tag><Sparkles size={11} aria-hidden="true" />{t('search.aiAnalyzing')}</Tag>}
          {validAiIntent && hasActiveFilters && <Tag>手动筛选优先</Tag>}
        </div>
      )}

      {!searched && (
        <EmptyState
          className="nv-search-empty-state"
          icon={<SearchIcon size={26} aria-hidden="true" />}
          title="搜索整个媒体库"
          description="输入片名、原名、番号、题材或演员后按 Enter 开始搜索。任何时候按 / 都可以快速回到搜索框。"
        />
      )}

      {people.length > 0 && page === 1 && !loading && (
        <section className="nv-search-person-section" aria-labelledby="search-person-title">
          <div className="mb-3 flex items-baseline gap-2">
            <h2 id="search-person-title" className="nv-section-title">人物</h2>
            <span className="text-[11px] text-[var(--nv-text-tertiary)]">{people.length}</span>
          </div>
          <ul className="nv-search-person-track scrollbar-hide flex gap-3 overflow-x-auto pb-2" aria-label="人物搜索结果">
            {people.map((person) => <PersonSearchCard key={person.id} person={person} />)}
          </ul>
        </section>
      )}

      {(searched || loading) && <MediaGrid mixedItems={results} loading={loading} />}

      {searched && !loading && !aiLoading && !hasAnyResults && (
        <EmptyState
          icon={<SearchIcon size={22} aria-hidden="true" />}
          title={searchError ? t('search.searchFailed') : t('search.noMatch')}
          description={searchError ? t('family.loadFailedHint') : hasActiveFilters ? t('search.noMatchHintFiltered') : t('search.noMatchHint')}
          action={searchError ? <Button onClick={() => setSearchAttempt((value) => value + 1)}>{t('family.retry')}</Button> : hasActiveFilters ? <Button variant="secondary" size="sm" onClick={clearFilters}>{t('search.clearFilterConditions')}</Button> : undefined}
        />
      )}

      {total > 0 && !loading && (
        <Pagination
          page={page}
          totalPages={totalPages}
          total={total}
          pageSize={size}
          pageSizeOptions={[20, 30, 50, 100]}
          onPageChange={setPage}
          onPageSizeChange={setSize}
        />
      )}
    </div>
  )
}

function PersonSearchCard({ person }: { person: Person }) {
  const [imageFailed, setImageFailed] = useState(false)
  const profileUrl = import.meta.env.MODE === 'demo' ? person.profile_url : streamApi.getPersonProfileUrl(person.id)

  return (
    <li className="nv-search-person-item">
      <Link to={`/person/${person.id}`} className="nv-search-person-link block no-underline" aria-label={`查看人物 ${person.name}`}>
        <div className="nv-search-person-artwork relative aspect-[4/5] overflow-hidden rounded-[var(--nv-radius-card)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-poster)]">
          {!imageFailed && profileUrl ? (
            <img
              src={profileUrl}
              alt=""
              className="h-full w-full object-cover"
              loading="lazy"
              onError={() => setImageFailed(true)}
            />
          ) : (
            <div className="flex h-full w-full items-center justify-center text-[var(--nv-text-tertiary)]">
              <User size={28} strokeWidth={1.4} aria-hidden="true" />
            </div>
          )}
        </div>
        <p className="mt-1.5 truncate text-xs font-medium text-[var(--nv-text-primary)]" title={person.name}>{person.name}</p>
        {person.orig_name && person.orig_name !== person.name && (
          <p className="mt-0.5 truncate text-[10px] text-[var(--nv-text-tertiary)]" title={person.orig_name}>{person.orig_name}</p>
        )}
      </Link>
    </li>
  )
}
