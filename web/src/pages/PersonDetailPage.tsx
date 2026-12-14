import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Film, LayoutGrid, List, User } from 'lucide-react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { personApi } from '@/api'
import type { Media, Person, Series } from '@/types'
import { useTranslation } from '@/i18n'
import MediaCard from '@/components/MediaCard'
import Pagination from '@/components/Pagination'
import PersonHero from '@/components/media/PersonHero'
import PersonWorkListRow from '@/components/media/PersonWorkListRow'
import { Button, EmptyState, PageContainer, Section } from '@/components/design-system'
import { usePagination } from '@/hooks/usePagination'
import { MediaGrid } from '@/ui'

type PersonWorkViewMode = 'poster' | 'list'

const PERSON_WORK_VIEW_STORAGE_KEY = 'nowen_person_work_view'
const DEFAULT_PERSON_WORKS_PAGE_SIZE = 24
const PERSON_WORKS_PAGE_SIZE_OPTIONS = [12, 24, 36, 48]

function readStoredPersonWorkView(): PersonWorkViewMode {
  try {
    return localStorage.getItem(PERSON_WORK_VIEW_STORAGE_KEY) === 'list' ? 'list' : 'poster'
  } catch {
    return 'poster'
  }
}

export default function PersonDetailPage() {
  const { id } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const { t } = useTranslation()

  const [person, setPerson] = useState<Person | null>(null)
  const [mediaList, setMediaList] = useState<Media[]>([])
  const [seriesList, setSeriesList] = useState<Series[]>([])
  const [loading, setLoading] = useState(true)
  const [worksLoading, setWorksLoading] = useState(true)
  const [viewMode, setViewMode] = useState<PersonWorkViewMode>(() => readStoredPersonWorkView())

  const changeViewMode = (mode: PersonWorkViewMode) => {
    setViewMode(mode)
    try {
      localStorage.setItem(PERSON_WORK_VIEW_STORAGE_KEY, mode)
    } catch {
      // ignore storage errors
    }
  }

  useEffect(() => {
    if (!id) {
      setPerson(null)
      setMediaList([])
      setSeriesList([])
      setLoading(false)
      setWorksLoading(false)
      return
    }

    const abortController = new AbortController()
    setLoading(true)
    setWorksLoading(true)

    personApi.getDetail(id)
      .then((res) => {
        if (!abortController.signal.aborted) setPerson(res.data.data)
      })
      .catch(() => {
        if (!abortController.signal.aborted) setPerson(null)
      })
      .finally(() => {
        if (!abortController.signal.aborted) setLoading(false)
      })

    personApi.getMedia(id)
      .then((res) => {
        if (!abortController.signal.aborted) {
          setMediaList(res.data.media || [])
          setSeriesList(res.data.series || [])
        }
      })
      .catch(() => {
        if (!abortController.signal.aborted) {
          setMediaList([])
          setSeriesList([])
        }
      })
      .finally(() => {
        if (!abortController.signal.aborted) setWorksLoading(false)
      })

    return () => abortController.abort()
  }, [id])

  if (loading) return <PersonDetailSkeleton />

  if (!person || !id) {
    return (
      <PageContainer className="py-12">
        <EmptyState
          icon={<User size={28} aria-hidden="true" />}
          title={t('personDetail.notFound')}
          action={<Button type="button" variant="secondary" onClick={() => navigate(-1)}>{t('personDetail.goBack')}</Button>}
        />
      </PageContainer>
    )
  }

  const totalWorks = mediaList.length + seriesList.length

  return (
    <div className="nv-person-detail-page nv-detail-content-ready">
      <PersonHero
        person={person}
        personId={id}
        javLibraryId={searchParams.get('jav_library') || undefined}
        movieCount={mediaList.length}
        seriesCount={seriesList.length}
        worksLoading={worksLoading}
        onBack={() => navigate(-1)}
      />

      <div className="nv-person-detail-content">
        {worksLoading ? (
          <WorksSkeleton announce viewMode={viewMode} />
        ) : totalWorks === 0 ? (
          <EmptyState
            icon={<Film size={26} aria-hidden="true" />}
            title={t('personDetail.noWorks')}
            description={person.orig_name && person.orig_name !== person.name ? person.orig_name : undefined}
          />
        ) : (
          <div className="nv-person-work-sections">
            {mediaList.length > 0 && (
              <PaginatedWorkSection
                title={t('personDetail.movies')}
                items={mediaList}
                pageKey="page"
                sizeKey="size"
                viewMode={viewMode}
                onChangeViewMode={changeViewMode}
                renderPoster={(media) => <MediaCard media={media} showBadges={false} />}
                renderListRow={(media) => <PersonWorkListRow media={media} />}
              />
            )}

            {seriesList.length > 0 && (
              <PaginatedWorkSection
                title={t('personDetail.tvShows')}
                items={seriesList}
                pageKey="tv_page"
                sizeKey="tv_size"
                viewMode={viewMode}
                onChangeViewMode={mediaList.length === 0 ? changeViewMode : undefined}
                renderPoster={(series) => <MediaCard series={series} showBadges={false} />}
                renderListRow={(series) => <PersonWorkListRow series={series} />}
              />
            )}
          </div>
        )}

        {person.tmdb_id > 0 && (
          <section className="nv-person-external-links" aria-labelledby="person-external-title">
            <h2 id="person-external-title">外部链接</h2>
            <a href={`https://www.themoviedb.org/person/${person.tmdb_id}`} target="_blank" rel="noopener noreferrer">TMDb</a>
          </section>
        )}
      </div>
    </div>
  )
}

interface PaginatedWorkSectionProps<T extends { id: string }> {
  title: string
  items: T[]
  pageKey: string
  sizeKey: string
  viewMode: PersonWorkViewMode
  onChangeViewMode?: (mode: PersonWorkViewMode) => void
  renderPoster: (item: T) => ReactNode
  renderListRow: (item: T) => ReactNode
}

function PaginatedWorkSection<T extends { id: string }>({
  title,
  items,
  pageKey,
  sizeKey,
  viewMode,
  onChangeViewMode,
  renderPoster,
  renderListRow,
}: PaginatedWorkSectionProps<T>) {
  const { t } = useTranslation()
  const sectionRef = useRef<HTMLDivElement>(null)
  const pagination = usePagination({
    initialSize: DEFAULT_PERSON_WORKS_PAGE_SIZE,
    syncToUrl: true,
    pageKey,
    sizeKey,
  })

  const totalPages = pagination.totalPages(items.length)
  const safePage = Math.min(pagination.page, totalPages)
  const pagedItems = useMemo(() => {
    const start = (safePage - 1) * pagination.size
    return items.slice(start, start + pagination.size)
  }, [items, safePage, pagination.size])

  const scrollToSectionTop = () => {
    sectionRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }

  return (
    <div ref={sectionRef} className="min-w-0">
      <Section
        title={title}
        action={(
          <div className="flex flex-wrap items-center gap-2.5">
            <span className="text-xs text-[var(--nv-text-tertiary)]">
              {t('personDetail.worksCount', { count: items.length })}
            </span>
            {onChangeViewMode && (
              <div
                className="inline-flex items-center rounded-lg border border-[var(--nv-border-default)] bg-[var(--nv-bg-surface)] p-0.5 text-xs"
                role="group"
                aria-label="作品视图切换"
              >
                <button
                  type="button"
                  onClick={() => onChangeViewMode('poster')}
                  aria-pressed={viewMode === 'poster'}
                  className={`inline-flex items-center gap-1 rounded-md px-2 py-1 font-medium transition ${
                    viewMode === 'poster'
                      ? 'bg-[var(--nv-bg-control)] text-[var(--nv-text-primary)] shadow-sm'
                      : 'text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]'
                  }`}
                >
                  <LayoutGrid size={12} aria-hidden="true" /> 海报视图
                </button>
                <button
                  type="button"
                  onClick={() => onChangeViewMode('list')}
                  aria-pressed={viewMode === 'list'}
                  className={`inline-flex items-center gap-1 rounded-md px-2 py-1 font-medium transition ${
                    viewMode === 'list'
                      ? 'bg-[var(--nv-bg-control)] text-[var(--nv-text-primary)] shadow-sm'
                      : 'text-[var(--nv-text-tertiary)] hover:text-[var(--nv-text-primary)]'
                  }`}
                >
                  <List size={12} aria-hidden="true" /> 列表视图
                </button>
              </div>
            )}
          </div>
        )}
      >
        <div className="space-y-4">
          {viewMode === 'list' ? (
            <div className="space-y-2.5">
              {pagedItems.map((item) => (
                <div key={item.id} className="min-w-0">
                  {renderListRow(item)}
                </div>
              ))}
            </div>
          ) : (
            <MediaGrid variant="poster">
              {pagedItems.map((item) => (
                <div key={item.id} className="min-w-0">
                  {renderPoster(item)}
                </div>
              ))}
            </MediaGrid>
          )}

          <Pagination
            page={safePage}
            totalPages={totalPages}
            total={items.length}
            pageSize={pagination.size}
            pageSizeOptions={PERSON_WORKS_PAGE_SIZE_OPTIONS}
            onPageChange={(nextPage) => {
              pagination.setPage(nextPage)
              scrollToSectionTop()
            }}
            onPageSizeChange={(nextSize) => {
              pagination.setSize(nextSize)
              scrollToSectionTop()
            }}
          />
        </div>
      </Section>
    </div>
  )
}

function PersonDetailSkeleton() {
  const { t } = useTranslation()
  const label = t('common.loading')
  return (
    <div className="nv-person-detail-page" role="status" aria-label={label}>
      <div className="nv-person-profile-hero">
        <div className="skeleton nv-person-back-button h-9 w-16 rounded-[var(--nv-radius-control)]" />
        <div className="nv-person-profile-layout">
          <div className="skeleton nv-person-profile-artwork aspect-square rounded-[var(--nv-radius-card)]" />
          <div className="min-w-0 space-y-3">
            <div className="skeleton h-8 w-40 max-w-full" />
            <div className="skeleton h-4 w-28 max-w-full" />
            <div className="skeleton h-4 w-64 max-w-full" />
          </div>
        </div>
      </div>
      <div className="nv-person-detail-content"><WorksSkeleton /></div>
    </div>
  )
}

function WorksSkeleton({ announce = false, viewMode = 'poster' }: { announce?: boolean; viewMode?: PersonWorkViewMode }) {
  const { t } = useTranslation()
  return (
    <div className="min-w-0 space-y-8" role={announce ? 'status' : undefined} aria-label={announce ? t('common.loading') : undefined}>
      {[8, 6].map((count, sectionIndex) => (
        <section key={sectionIndex} className="space-y-3">
          <div className="skeleton h-5 w-24" />
          {viewMode === 'list' ? (
            <div className="space-y-2.5">
              {Array.from({ length: Math.min(count, 4) }).map((_, index) => (
                <div key={index} className="flex items-center gap-3 rounded-xl border border-[var(--nv-border-subtle)] p-3">
                  <div className="skeleton aspect-[2/3] w-16 shrink-0 rounded-lg" />
                  <div className="min-w-0 flex-1 space-y-2">
                    <div className="skeleton h-4 w-2/3" />
                    <div className="skeleton h-3 w-1/3" />
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <MediaGrid variant="poster">
              {Array.from({ length: count }).map((_, index) => (
                <div key={index} className="min-w-0">
                  <div className="skeleton aspect-[2/3] rounded-[var(--nv-radius-card)]" />
                  <div className="skeleton mt-2 h-3 w-3/4" />
                </div>
              ))}
            </MediaGrid>
          )}
        </section>
      ))}
    </div>
  )
}
