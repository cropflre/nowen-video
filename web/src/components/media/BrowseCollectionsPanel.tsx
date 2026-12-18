import { useEffect, useId, useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Calendar, Layers, ListVideo, X } from 'lucide-react'
import { collectionApi } from '@/api'
import { Button, EmptyState, Surface } from '@/components/design-system'
import Pagination from '@/components/Pagination'
import LibraryBrowseToolbar, {
  LIBRARY_DEFAULT_PAGE_SIZE, LIBRARY_DEFAULT_SORT, LIBRARY_PAGE_SIZES,
  parseLibraryPageSize, parseLibrarySort, parseLibraryViewMode,
} from '@/components/library/LibraryBrowseToolbar'
import { LibraryFilterChip, LibraryFilterGroup } from '@/components/library/LibraryFilterGroups'
import { usePageCache } from '@/hooks/usePageCache'
import { useTranslation } from '@/i18n'
import { MediaGrid } from '@/ui'
import { positiveCollectionPage, safeBrowseCollectionsReturn, safeLibraryCollectionsReturn } from '@/utils/collectionNavigation'
import CollectionCard from './CollectionCard'

const latestDecade = Math.min(2090, Math.floor(new Date().getFullYear() / 10) * 10)
const decades = Array.from({ length: (latestDecade - 1900) / 10 + 1 }, (_, i) => latestDecade - i * 10)
const countOptions = [2, 3, 5, 10]
const emptyLibraryNames = new Map<string, string>()

export default function BrowseCollectionsPanel({ libraryId, libraryPicker, libraryNames = emptyLibraryNames, mode = 'browse' }: {
  libraryId: string
  libraryPicker?: ReactNode
  libraryNames?: ReadonlyMap<string, string>
  mode?: 'browse' | 'library'
}) {
  const { t, locale } = useTranslation()
  const [params, setParams] = useSearchParams()
  const keyword = params.get('cq') || ''
  const inLibrary = mode === 'library'
  const pageKey = inLibrary ? 'page' : 'cpage'
  const sizeKey = inLibrary ? 'limit' : 'size'
  const size = parseLibraryPageSize(params.get(sizeKey))
  const sort = parseLibrarySort(params.get('sort'))
  const view = parseLibraryViewMode(params.get('view'))
  const includeGenres = view === 'list'
  const page = positiveCollectionPage(params.get(pageKey))
  const decadeParam = Number(params.get('cyear'))
  const countParam = Number(params.get('cmin'))
  const decade = decades.includes(decadeParam) ? decadeParam : 0
  const minCount = countOptions.includes(countParam) ? countParam : 0
  const [input, setInput] = useState(keyword)
  const [showFilters, setShowFilters] = useState(() => decade > 0 || minCount > 0)
  const filterPanelId = useId()
  const browseReturn = inLibrary ? undefined : safeBrowseCollectionsReturn(`/browse?${params}`) ?? '/browse?type=collection'
  const libraryReturn = inLibrary ? safeLibraryCollectionsReturn(`/library/${encodeURIComponent(libraryId)}?${params}`, libraryId) ?? undefined : undefined

  useEffect(() => { setInput(keyword) }, [keyword])
  useEffect(() => {
    const nextKeyword = input.trim()
    if (nextKeyword === keyword) return
    const timer = window.setTimeout(() => {
      setParams(previous => {
        const next = new URLSearchParams(previous)
        if (nextKeyword) next.set('cq', nextKeyword)
        else next.delete('cq')
        next.delete(pageKey)
        return next
      }, { replace: true })
    }, 220)
    return () => window.clearTimeout(timer)
  }, [input, keyword, pageKey, setParams])

  const { data, loading, error, refetch } = usePageCache(
    `browse:collections:${JSON.stringify([libraryId, keyword, decade, minCount, page, size, sort, locale, includeGenres])}`,
    async () => {
      const res = await collectionApi.listByLibrary({
        page, size, sort, locale, library_id: libraryId || undefined, keyword: keyword || undefined,
        decade: decade || undefined, min_count: minCount || undefined, include_genres: includeGenres ? 1 : undefined,
      })
      return { items: res.data.data ?? [], total: res.data.total }
    },
    { ttl: 15_000, keepStaleOnError: false },
  )
  const total = data?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / size))
  const changePage = (nextPage: number) => setParams(previous => {
    const next = new URLSearchParams(previous)
    if (nextPage <= 1) next.delete(pageKey)
    else next.set(pageKey, String(nextPage))
    return next
  }, { replace: true })

  const updateOptions = (changes: Record<string, string | null>, resetPage = true) => setParams(previous => {
    const next = new URLSearchParams(previous)
    for (const [key, value] of Object.entries(changes)) {
      if (value) next.set(key, value)
      else next.delete(key)
    }
    if (resetPage) next.delete(pageKey)
    return next
  }, { replace: true })
  const filterCount = Number(decade > 0) + Number(minCount > 0)
  const hasFilters = filterCount > 0

  const cards = data?.items.map((collection) => {
    const name = inLibrary ? undefined : libraryNames.get(collection.library_id)
    return <CollectionCard
      key={`${collection.library_id}:${collection.id}`}
      collection={collection}
      variant={view}
      libraryId={collection.library_id}
      sourceLabel={name ? t('browse.sourceName', { name }) : undefined}
      libraryPage={inLibrary ? page : undefined}
      libraryReturn={libraryReturn}
      browseReturn={browseReturn}
    />
  })

  return (
    <section className="space-y-4" aria-label={t(inLibrary ? 'browse.libraryCollections' : 'browse.collections')}>
      <LibraryBrowseToolbar
        search={input} searchLabel={t('browse.collectionSearch')} onSearch={setInput} searchMaxLength={200}
        sort={sort} onSort={(next) => updateOptions({ sort: next === LIBRARY_DEFAULT_SORT ? null : next })}
        view={view} onView={(next) => updateOptions({ view: next === 'grid' ? null : next }, false)}
        filtersOpen={showFilters} filterCount={filterCount} filterPanelId={filterPanelId}
        onToggleFilters={() => setShowFilters((visible) => !visible)} scopePicker={libraryPicker}
      />
      {showFilters && (
        <Surface id={filterPanelId} variant="glass" className="space-y-2.5 p-3 sm:p-4" role="group" aria-label={t('browse.collectionFilters')}>
          <LibraryFilterGroup icon={<Calendar size={12} />} label={t('browse.collectionDecade')}>
            <LibraryFilterChip selected={!decade} onClick={() => updateOptions({ cyear: null })}>{t('browse.collectionAnyDecade')}</LibraryFilterChip>
            {decades.map(value => <LibraryFilterChip key={value} selected={decade === value} onClick={() => updateOptions({ cyear: String(value) })}>
              {t('browse.collectionDecadeValue', { year: value })}
            </LibraryFilterChip>)}
          </LibraryFilterGroup>
          <LibraryFilterGroup icon={<ListVideo size={12} />} label={t('browse.collectionMinimum')}>
            <LibraryFilterChip selected={!minCount} onClick={() => updateOptions({ cmin: null })}>{t('browse.collectionAnyMinimum')}</LibraryFilterChip>
            {countOptions.map(value => <LibraryFilterChip key={value} selected={minCount === value} onClick={() => updateOptions({ cmin: String(value) })}>
              {t('browse.collectionMinimumValue', { count: value })}
            </LibraryFilterChip>)}
          </LibraryFilterGroup>
          {hasFilters && <div className="flex justify-end border-t border-[var(--nv-border-subtle)] pt-2.5">
            <Button type="button" variant="ghost" size="sm" onClick={() => updateOptions({ cyear: null, cmin: null })}>
              <X size={13} aria-hidden="true" />{t('browse.collectionClearFilters')}
            </Button>
          </div>}
        </Surface>
      )}
      {!loading && !error && <p className="text-xs text-[var(--nv-text-secondary)]" aria-live="polite">{t(inLibrary ? 'browse.libraryCollectionCount' : 'browse.collectionCount', { count: total })}</p>}
      {loading ? (
        <div aria-busy="true" aria-label={t('browse.collectionLoading')}>
          {view === 'list' ? (
            <div className="divide-y divide-[var(--nv-border-subtle)] border-y border-[var(--nv-border-subtle)]">
              {Array.from({ length: 8 }, (_, index) => <div key={index} className="flex items-center gap-3 py-2.5">
                <div className="skeleton h-16 w-11 shrink-0 rounded-[9px]" />
                <div className="flex-1 space-y-2"><div className="skeleton h-3 w-3/4" /><div className="skeleton h-2.5 w-1/2" /></div>
              </div>)}
            </div>
          ) : (
            <MediaGrid variant={view === 'poster' ? 'poster' : 'standard'}>
              {Array.from({ length: 6 }, (_, index) => <div key={index} className="skeleton aspect-[2/3] rounded-[var(--nv-radius-card)]" />)}
            </MediaGrid>
          )}
        </div>
      ) : error ? (
        <EmptyState icon={<Layers size={24} aria-hidden="true" />} title={t('browse.collectionError')}
          action={<Button onClick={() => void refetch(false)}>{t('family.retry')}</Button>} />
      ) : page > totalPages ? (
        <EmptyState icon={<Layers size={24} aria-hidden="true" />} title={t('browse.collectionPageMissing')}
          action={<Button onClick={() => changePage(1)}>{t('browse.collectionFirstPage')}</Button>} />
      ) : !data?.items.length ? (
        <EmptyState icon={<Layers size={24} aria-hidden="true" />} title={t(keyword || hasFilters ? 'browse.collectionNoMatch' : 'browse.collectionEmpty')}
          action={keyword ? <Button variant="secondary" onClick={() => setInput('')}>{t('browse.collectionClear')}</Button> : undefined} />
      ) : view === 'list' ? (
        <div className="divide-y divide-[var(--nv-border-subtle)] border-y border-[var(--nv-border-subtle)]">{cards}</div>
      ) : (
        <MediaGrid variant={view === 'poster' ? 'poster' : 'standard'}>{cards}</MediaGrid>
      )}
      <Pagination page={page} totalPages={totalPages} total={total} pageSize={size} pageSizeOptions={LIBRARY_PAGE_SIZES}
        onPageChange={changePage} onPageSizeChange={(next) => updateOptions({ [sizeKey]: next === LIBRARY_DEFAULT_PAGE_SIZE ? null : String(next) })} />
    </section>
  )
}
