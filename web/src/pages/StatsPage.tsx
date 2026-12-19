import { useEffect, useMemo, useState } from 'react'
import { BarChart3, ChevronLeft, ChevronRight, Clapperboard, Clock, Film, Heart, LayoutGrid, List, Play, Sparkles } from 'lucide-react'
import { statsApi, streamApi } from '@/api'
import { useTranslation } from '@/i18n'
import type { UserStatsOverview } from '@/types'
import { Button, EmptyState, Section, Tag } from '@/components/design-system'
import PageLoader from '@/components/PageLoader'
import './stats-page.css'

export default function StatsPage() {
  const [stats, setStats] = useState<UserStatsOverview | null>(null)
  const [loading, setLoading] = useState(true)
  const [activeDate, setActiveDate] = useState<string | null>(null)
  const { t } = useTranslation()

  useEffect(() => {
    const fetchStats = async () => {
      try {
        const res = await statsApi.getMyStats()
        setStats(res.data.data)
      } catch {
        // 保持原有静默失败行为。
      } finally {
        setLoading(false)
      }
    }
    fetchStats()
  }, [])

  const dailyMax = useMemo(() => {
    if (!stats?.daily_stats?.length) return 0
    return Math.max(...stats.daily_stats.map((day) => Number(day.total_minutes) || 0))
  }, [stats?.daily_stats])

  const peakDay = stats?.daily_stats?.find((day) => Number(day.total_minutes) === dailyMax)
  const activeDay = stats?.daily_stats?.find((day) => day.date === activeDate) ?? peakDay

  if (loading) {
    return <PageLoader />
  }

  if (!stats) {
    return (
      <EmptyState icon={<BarChart3 size={28} />} title={t('stats.noData')} description={t('stats.noDataHint')} />
    )
  }

  const statItems = [
    {
      icon: Clock,
      tone: 'indigo',
      label: t('stats.totalWatchTime'),
      value: t('stats.hours', { hours: stats.total_hours.toFixed(1) }),
      subValue: t('stats.minutes', { minutes: stats.total_minutes.toFixed(0) }),
    },
    {
      icon: Film,
      tone: 'cyan',
      label: t('stats.watchedCount'),
      value: t('stats.countUnit', { count: String(stats.most_watched?.length || 0) }),
      subValue: t('stats.growing'),
    },
    {
      icon: Heart,
      tone: 'rose',
      label: t('stats.favoriteGenre'),
      value: stats.top_genres?.[0]?.genres?.split(',')[0] || t('stats.noGenre'),
      subValue: stats.top_genres?.[0] ? t('stats.minutes', { minutes: Number(stats.top_genres[0].total_minutes).toFixed(0) }) : '',
    },
    {
      icon: BarChart3,
      tone: 'amber',
      label: t('stats.dailyAvg'),
      value: stats.daily_stats?.length
        ? t('stats.dailyAvgMinutes', { minutes: (stats.total_minutes / Math.max(stats.daily_stats.length, 1)).toFixed(0) })
        : t('stats.dailyAvgMinutes', { minutes: '0' }),
      subValue: t('stats.last30Days'),
    },
  ]

  return (
    <div className="nv-stats-page min-w-0">
      <div className="space-y-8">
        <header className="nv-stats-hero">
          <div className="nv-stats-hero-copy">
            <span className="nv-stats-kicker"><Sparkles size={14} aria-hidden="true" />{t('stats.reel')}</span>
            <h1>{t('stats.title')}</h1>
            <p>{t('stats.subtitle')}</p>
          </div>
          <div className="nv-stats-hero-art" aria-hidden="true">
            <span className="nv-stats-orbit" />
            <Clapperboard className="nv-stats-clapper" size={72} strokeWidth={1.35} />
            <span className="nv-stats-play"><Play size={16} fill="currentColor" /></span>
            <Sparkles className="nv-stats-spark" size={25} strokeWidth={1.5} />
          </div>
        </header>

        <section aria-label={t('stats.title')} className="nv-stats-metrics">
          {statItems.map(({ icon: Icon, tone, label, value, subValue }) => (
            <div key={label} className="nv-stats-metric" data-tone={tone}>
              <span className="nv-stats-icon"><Icon size={18} aria-hidden="true" /></span>
              <p className="nv-stats-label">{label}</p>
              <p className="nv-stats-value" title={value}>{value}</p>
              {subValue && <p className="nv-stats-note">{subValue}</p>}
            </div>
          ))}
        </section>

        {stats.daily_stats && stats.daily_stats.length > 0 && (
          <Section title={t('stats.dailyTrend')} description={t('stats.last30Days')}>
            <div className="nv-stats-panel">
              {activeDay && (
                <div className="nv-stats-readout">
                  <span><Sparkles size={15} aria-hidden="true" />{activeDay === peakDay && dailyMax > 0 ? t('stats.peakDay') : t('stats.selectedDay')}</span>
                  <strong>{activeDay.date}</strong>
                  <span>{t('stats.minutes', { minutes: Number(activeDay.total_minutes).toFixed(0) })}</span>
                </div>
              )}
              <div role="group" aria-label={t('stats.dailyTrend')} className="nv-stats-trend">
                {stats.daily_stats.map((day, index) => {
                  const minutes = Math.max(0, Number(day.total_minutes) || 0)
                  const height = dailyMax > 0 ? Math.max(2, (minutes / dailyMax) * 100) : 2
                  const label = t('stats.minutes', { minutes: minutes.toFixed(0) })
                  const selected = activeDay?.date === day.date
                  return (
                    <button
                      type="button"
                      key={day.date}
                      className="nv-stats-day"
                      aria-label={day.date + ' · ' + label}
                      aria-pressed={selected}
                      title={day.date + ' · ' + label}
                      onClick={() => setActiveDate(day.date)}
                      onPointerEnter={(event) => { if (event.pointerType === 'mouse') setActiveDate(day.date) }}
                    >
                      <span className="nv-stats-bar-slot">
                        <span className="nv-stats-bar" style={{ height: height + '%' }} />
                      </span>
                      <span className="nv-stats-date" aria-hidden="true">
                        {selected || index === 0 || index === stats.daily_stats.length - 1 || index % 5 === 0 ? day.date.slice(5) : '\u00a0'}
                      </span>
                    </button>
                  )
                })}
              </div>
            </div>
          </Section>
        )}

        {stats.top_genres && stats.top_genres.length > 0 && (
          <Section title={t('stats.topGenres')}>
            <div className="nv-stats-panel nv-stats-genres">
              {stats.top_genres.map((genre, index) => {
                const maxMinutes = Number(stats.top_genres?.[0]?.total_minutes) || 1
                const minutes = Number(genre.total_minutes) || 0
                const percentage = Math.min(100, (minutes / maxMinutes) * 100)
                const name = String(genre.genres || '').split(',')[0]
                return (
                  <div key={`${name}-${index}`} className="nv-stats-genre">
                    <span className="nv-stats-genre-rank" aria-hidden="true">{index + 1}</span>
                    <span className="truncate text-sm font-medium text-[var(--nv-text-primary)]" title={name}>{name}</span>
                    <div className="nv-stats-meter" aria-hidden="true">
                      <div className="nv-stats-meter-fill" style={{ width: `${percentage}%` }} />
                    </div>
                    <span className="min-w-16 text-right text-xs text-[var(--nv-text-tertiary)]">{t('stats.minutes', { minutes: minutes.toFixed(0) })}</span>
                  </div>
                )
              })}
            </div>
          </Section>
        )}

        <MostWatchedSection />
      </div>
    </div>
  )
}

// Fetch the ranking independently so turning a page never reloads the other report cards.
function MostWatchedSection() {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [view, setView] = useState<'posters' | 'list'>('posters')
  const [attempt, setAttempt] = useState(0)
  const [ranking, setRanking] = useState<{ data: UserStatsOverview['most_watched']; total: number; page: number; size: number } | null>(null)
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    const request = new AbortController()
    setLoading(true)
    setFailed(false)
    statsApi.getMostWatched(page, 12, request.signal).then(({ data }) => {
      if (!request.signal.aborted) setRanking(data)
    }).catch(() => {
      if (!request.signal.aborted) setFailed(true)
    }).finally(() => {
      if (!request.signal.aborted) setLoading(false)
    })
    return () => request.abort()
  }, [page, attempt])

  if (!loading && !failed && !ranking?.total) return null

  const totalPages = ranking ? Math.ceil(ranking.total / ranking.size) : 0

  return (
    <Section title={t('stats.mostWatched')} action={
      <div className="nv-stats-view-switch">
        <Button size="sm" variant={view === 'posters' ? 'secondary' : 'ghost'} aria-pressed={view === 'posters'} onClick={() => setView('posters')}>
          <LayoutGrid size={15} aria-hidden="true" /><span>{t('stats.posterView')}</span>
        </Button>
        <Button size="sm" variant={view === 'list' ? 'secondary' : 'ghost'} aria-pressed={view === 'list'} onClick={() => setView('list')}>
          <List size={16} aria-hidden="true" /><span>{t('stats.listView')}</span>
        </Button>
      </div>
    }>
      <div aria-busy={loading}>
        {!ranking && loading && <PageLoader />}
        {failed && (
          <div className="nv-stats-panel mb-3 flex flex-wrap items-center justify-between gap-2" role="alert">
            <p>{t('stats.rankingLoadFailed')}</p>
            <Button size="sm" variant="secondary" onClick={() => setAttempt((current) => current + 1)}>{t('stats.retryRanking')}</Button>
          </div>
        )}
        {ranking && (
          <>
            <ul className={view === 'posters'
              ? 'grid grid-cols-2 gap-x-4 gap-y-5 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6'
              : 'nv-stats-panel nv-stats-watch-list'}>
              {ranking.data.map((item, index) => {
                const rank = (ranking.page - 1) * ranking.size + index + 1
                const poster = item.poster_path && (item.media_type === 'series'
                  ? streamApi.getSeriesPosterUrl(item.media_id)
                  : streamApi.getPosterUrl(item.media_id))
                const minutes = t('stats.minutes', { minutes: Number(item.total_minutes).toFixed(0) })
                const rankLabel = t('stats.rank', { rank: String(rank) })
                const image = poster ? (
                  <img src={poster} alt="" className="h-full w-full object-cover" loading="lazy" />
                ) : (
                  <div className="flex h-full items-center justify-center text-[var(--nv-text-tertiary)]">
                    <Film size={view === 'list' ? 16 : 30} aria-hidden="true" />
                  </div>
                )
                return view === 'posters' ? (
                  <li key={item.media_type + ':' + item.media_id} className="nv-stats-poster min-w-0">
                    <div className="relative aspect-[2/3] overflow-hidden rounded-[var(--nv-radius-card)] bg-[var(--nv-bg-surface-soft)] shadow-[var(--nv-shadow-card)]">
                      {image}
                      <span className="nv-stats-poster-rank" aria-label={rankLabel}>#{rank}</span>
                      <div className="absolute bottom-2 right-2"><Tag>{minutes}</Tag></div>
                    </div>
                    <h3 className="mt-2.5 truncate px-0.5 text-sm font-medium text-[var(--nv-text-primary)]" title={String(item.title)}>{String(item.title)}</h3>
                  </li>
                ) : (
                  <li key={item.media_type + ':' + item.media_id} className="nv-stats-watch-row">
                    <span className="nv-stats-genre-rank" aria-label={rankLabel}>{rank}</span>
                    <span className="nv-stats-watch-thumb">{image}</span>
                    <h3 className="truncate text-sm font-medium text-[var(--nv-text-primary)]" title={String(item.title)}>{String(item.title)}</h3>
                    <span className="nv-stats-watch-time">{minutes}</span>
                  </li>
                )
              })}
            </ul>
            {totalPages > 1 && (
              <nav className="nv-stats-watch-pagination" aria-label={t('stats.mostWatched')}>
                <Button size="sm" variant="secondary" iconOnly aria-label={t('pagination.prev')} disabled={loading || ranking.page <= 1} onClick={() => setPage(ranking.page - 1)}>
                  <ChevronLeft size={16} aria-hidden="true" />
                </Button>
                <span aria-live="polite">{t('stats.pageSummary', { page: String(ranking.page), pages: String(totalPages), total: String(ranking.total) })}</span>
                <Button size="sm" variant="secondary" iconOnly aria-label={t('pagination.next')} disabled={loading || ranking.page >= totalPages} onClick={() => setPage(ranking.page + 1)}>
                  <ChevronRight size={16} aria-hidden="true" />
                </Button>
              </nav>
            )}
          </>
        )}
      </div>
    </Section>
  )
}
