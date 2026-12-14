import { Calendar, Clock, Film, Play, Star, Tv } from 'lucide-react'
import { Link } from 'react-router-dom'
import { streamApi } from '@/api'
import { Tag } from '@/components/design-system'
import { usePosterVersion } from '@/stores/mediaRefresh'
import type { Media, Series } from '@/types'
import { MediaArtwork } from '@/ui'
import { parseMediaGenres } from '@/utils/format'

interface PersonWorkListRowProps {
  media?: Media
  series?: Series
}

interface NormalizedPersonWork {
  id: string
  isSeries: boolean
  detailTo: string
  playTo: string
  title: string
  origTitle: string
  code: string
  dateLabel: string
  durationLabel: string
  studioLabel: string
  resolution: string
  videoCodec: string
  rating: number
  overview: string
  genres: string[]
  posterUrl: string
  hasPoster: boolean
}

function formatRuntimeLabel(media?: Media, series?: Series): string {
  if (series) {
    const parts: string[] = []
    if (series.season_count > 0) parts.push(`${series.season_count} 季`)
    if (series.episode_count > 0) parts.push(`${series.episode_count} 集`)
    return parts.join(' · ')
  }
  if (!media) return ''
  const minutes = media.runtime > 0 ? media.runtime : media.duration > 0 ? Math.round(media.duration / 60) : 0
  if (minutes <= 0) return ''
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  return h > 0 ? `${h}h ${m}m` : `${m} 分钟`
}

function normalizePersonWork(posterVersion: number, media?: Media, series?: Series): NormalizedPersonWork {
  const isSeries = !!series || !!media?.series_id
  const targetSeries = series || media?.series
  const id = series ? series.id : media!.id
  const title = series ? series.title : media!.title
  const origTitle = series ? series.orig_title : media!.orig_title
  const year = series ? series.year : media!.year
  const rating = series ? series.rating : media!.rating
  const rawGenres = series ? series.genres : media!.genres

  const detailTo = series
    ? `/series/${series.id}`
    : media!.series_id
      ? `/series/${media!.series_id}`
      : `/media/${media!.id}`

  const playTo = series
    ? `/series/${series.id}`
    : media!.series_id
      ? `/series/${media!.series_id}`
      : `/play/${media!.id}`

  const posterUrl = series
    ? streamApi.getSeriesPosterUrl(series.id, posterVersion)
    : media!.series_id
      ? streamApi.getSeriesPosterUrl(media!.series_id, posterVersion)
      : streamApi.getPosterUrl(media!.id, posterVersion)

  const hasPoster = series
    ? !!series.poster_path
    : media!.series_id
      ? !!(targetSeries?.poster_path || media!.poster_path)
      : !!media!.poster_path

  const dateLabel = !isSeries
    ? media?.release_date || media?.premiered || (year > 0 ? String(year) : '')
    : year > 0
      ? String(year)
      : ''

  return {
    id,
    isSeries,
    detailTo,
    playTo,
    title,
    origTitle: origTitle && origTitle !== title ? origTitle : '',
    code: !isSeries ? (media?.num || '').trim() : '',
    dateLabel,
    durationLabel: formatRuntimeLabel(media, series),
    studioLabel: !isSeries ? media?.maker || media?.studio || '' : series?.studio || '',
    resolution: !isSeries ? media?.resolution || '' : '',
    videoCodec: !isSeries ? media?.video_codec || '' : '',
    rating,
    overview: (series ? series.overview : media!.overview) || '',
    genres: parseMediaGenres(rawGenres).slice(0, 6),
    posterUrl,
    hasPoster,
  }
}

/** 演员详情页「列表视图」单行作品卡片，同时兼容电影（含番号）与剧集条目。 */
export default function PersonWorkListRow({ media, series }: PersonWorkListRowProps) {
  const posterVersion = usePosterVersion()
  const item = normalizePersonWork(posterVersion, media, series)

  return (
    <article className="group flex w-full min-w-0 items-start gap-3 overflow-hidden rounded-xl border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface)] p-3 transition-colors hover:border-[var(--nv-action-primary)]/65 sm:items-center">
      <Link
        to={item.detailTo}
        aria-label={`查看 ${item.title} 详情`}
        className="block w-14 shrink-0 overflow-hidden rounded-lg bg-[var(--nv-bg-control)] sm:w-16"
      >
        <MediaArtwork
          src={item.hasPoster ? item.posterUrl : null}
          alt={item.title}
          ratio="poster"
          className="h-full w-full"
          fallback={(
            <div className="flex h-full w-full items-center justify-center text-[var(--nv-text-tertiary)]">
              {item.isSeries ? <Tv size={18} aria-hidden="true" /> : <Film size={18} aria-hidden="true" />}
            </div>
          )}
        />
      </Link>

      <div className="min-w-0 flex-1 space-y-1.5">
        <div className="flex min-w-0 items-center gap-1.5">
          {item.code && !item.title.toUpperCase().startsWith(item.code.toUpperCase()) && (
            <span className="shrink-0 rounded bg-[var(--nv-bg-control)] px-1.5 py-0.5 font-mono text-[11px] font-semibold text-[var(--nv-action-primary)]">
              {item.code}
            </span>
          )}
          <Link
            to={item.detailTo}
            title={item.title}
            className="block min-w-0 flex-1 truncate text-sm font-semibold text-[var(--nv-text-primary)] hover:text-[var(--nv-action-primary)]"
          >
            {item.title}
          </Link>
          {item.resolution && (
            <Tag tone="quality" className="shrink-0">
              {item.resolution}
              {item.videoCodec ? ` · ${item.videoCodec.toUpperCase()}` : ''}
            </Tag>
          )}
          {item.rating > 0 && (
            <Tag tone="rating" className="shrink-0">
              <Star size={10} fill="currentColor" aria-hidden="true" />
              {item.rating.toFixed(1)}
            </Tag>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-[var(--nv-text-tertiary)]">
          {item.dateLabel && (
            <span className="inline-flex items-center gap-1">
              <Calendar size={11} aria-hidden="true" />
              {item.dateLabel}
            </span>
          )}
          {item.durationLabel && (
            <span className="inline-flex items-center gap-1">
              <Clock size={11} aria-hidden="true" />
              {item.durationLabel}
            </span>
          )}
          {item.studioLabel && (
            <span className="text-[var(--nv-text-secondary)]">{item.studioLabel}</span>
          )}
        </div>

        {item.overview && (
          <p className="line-clamp-1 text-xs text-[var(--nv-text-tertiary)] sm:line-clamp-2">
            {item.overview}
          </p>
        )}

        {item.genres.length > 0 && (
          <div className="flex flex-wrap gap-1 pt-0.5">
            {item.genres.map((genre) => (
              <Link key={genre} to={`/search?q=${encodeURIComponent(genre)}`} title={genre}>
                <Tag>{genre}</Tag>
              </Link>
            ))}
          </div>
        )}
      </div>

      <div className="flex shrink-0 items-center gap-1.5 self-center">
        <Link
          to={item.playTo}
          aria-label={item.isSeries ? `查看系列 ${item.title}` : `播放 ${item.title}`}
          className="inline-flex h-8 items-center gap-1 rounded-lg bg-[var(--nv-action-primary)] px-3 text-xs font-medium text-white transition-colors hover:bg-[var(--nv-action-primary-hover)]"
        >
          {item.isSeries ? <Tv size={12} aria-hidden="true" /> : <Play size={12} fill="currentColor" aria-hidden="true" />}
          <span className="hidden sm:inline">{item.isSeries ? '剧集' : '播放'}</span>
        </Link>
      </div>
    </article>
  )
}
