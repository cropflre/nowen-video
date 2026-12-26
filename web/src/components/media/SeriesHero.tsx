import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Heart, Link2, MessageSquareText, MoreHorizontal, Play, Share2, Trash2, Tv, Unlink } from 'lucide-react'
import type { Media, Series } from '@/types'
import { streamApi } from '@/api'
import { Button, Tag, buttonClassName } from '@/components/design-system'
import { HeroContent, MediaArtwork } from '@/ui'
import DetailActionMenu from './DetailActionMenu'

interface SeriesHeroProps {
  series: Series
  playEpisode: Media | null
  playLabel: string
  isFavorited: boolean
  isAdmin: boolean
  posterVersion: number
  onFavorite: () => void
  onManualMatch: () => void
  onUnmatch: () => void
  onDelete: () => void
  onShare: () => void
  onBatchMatchDanmaku?: () => void
  matchingDanmaku?: boolean
}

export default function SeriesHero({
  series,
  playEpisode,
  playLabel,
  isFavorited,
  isAdmin,
  posterVersion,
  onFavorite,
  onManualMatch,
  onUnmatch,
  onDelete,
  onShare,
  onBatchMatchDanmaku,
  matchingDanmaku = false,
}: SeriesHeroProps) {
  const [imageLoaded, setImageLoaded] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)
  const menuButtonRef = useRef<HTMLButtonElement>(null)
  const genres = (series.genres || '').split(',').map((item) => item.trim()).filter(Boolean)
  // 简介全文只在 Hero 出现一次（可展开），简介 tab 不再重复全文。
  const [overviewExpanded, setOverviewExpanded] = useState(false)
  const isLongOverview = (series.overview?.length || 0) > 200

  useEffect(() => {
    setImageLoaded(false)
  }, [posterVersion, series.backdrop_path, series.id])

  const closeAndRun = (action: () => void) => {
    setMenuOpen(false)
    action()
  }

  const actions = (
    <>
      {playEpisode && (
        <Link to={`/play/${playEpisode.id}`} className={buttonClassName({ variant: 'primary', size: 'lg' })} data-variant="primary" data-size="lg">
          <Play size={17} fill="currentColor" aria-hidden="true" />
          {playLabel}
        </Link>
      )}

      <Button type="button" variant="secondary" size="lg" onClick={onFavorite} disabled={!playEpisode} title={isFavorited ? '移出想看' : '加入想看'} aria-label={isFavorited ? '移出想看' : '加入想看'} aria-pressed={isFavorited}>
        <Heart size={18} fill={isFavorited ? 'currentColor' : 'none'} aria-hidden="true" />
        {isFavorited ? '已加入想看' : '想看'}
      </Button>

      <Button ref={menuButtonRef} type="button" variant="secondary" size="lg" iconOnly onClick={() => setMenuOpen((open) => !open)} aria-label="更多操作" aria-haspopup="menu" aria-expanded={menuOpen}>
        <MoreHorizontal size={19} aria-hidden="true" />
      </Button>

      <DetailActionMenu open={menuOpen} anchorRef={menuButtonRef} ariaLabel="更多操作" onClose={() => setMenuOpen(false)}>
        <div className="px-2.5 py-1.5 text-[10px] font-semibold uppercase tracking-[0.12em] text-[var(--nv-text-tertiary)]">观影操作</div>
        <MenuItem icon={<Share2 size={14} />} label="分享链接" onClick={() => closeAndRun(onShare)} />
        {isAdmin && (
          <>
            <div className="px-2.5 py-1.5 text-[10px] font-semibold uppercase tracking-[0.12em] text-[var(--nv-text-tertiary)]">剧集管理</div>
            {onBatchMatchDanmaku && (
              <MenuItem
                icon={<MessageSquareText size={14} />}
                label={matchingDanmaku ? '匹配弹幕中…' : '整季匹配弹幕'}
                onClick={() => { if (!matchingDanmaku) closeAndRun(onBatchMatchDanmaku) }}
              />
            )}
            <MenuItem icon={<Link2 size={14} />} label="手动匹配剧集" onClick={() => closeAndRun(onManualMatch)} />
            <MenuItem icon={<Unlink size={14} />} label="解除匹配剧集" onClick={() => closeAndRun(onUnmatch)} />
            <MenuItem icon={<Trash2 size={14} />} label="删除剧集" onClick={() => closeAndRun(onDelete)} danger />
          </>
        )}
      </DetailActionMenu>
    </>
  )

  return (
    <section className="nv-detail-hero nv-series-hero relative border-b border-[var(--nv-border-subtle)] bg-[var(--nv-bg-canvas)]">
      <div className="nv-series-backdrop absolute inset-0 overflow-hidden" aria-hidden="true">
        {series.backdrop_path ? (
          <img
            key={`series-backdrop-${series.id}-${posterVersion}`}
            src={streamApi.getSeriesBackdropUrl(series.id, posterVersion)}
            alt=""
            className={`h-full w-full object-cover object-center transition-opacity duration-300 ${imageLoaded ? 'opacity-100' : 'opacity-0'}`}
            onLoad={() => setImageLoaded(true)}
          />
        ) : series.poster_path ? (
          <img
            key={`series-backdrop-poster-${series.id}-${posterVersion}`}
            src={streamApi.getSeriesPosterUrl(series.id, posterVersion)}
            alt=""
            className="h-full w-full scale-110 object-cover opacity-30 blur-2xl"
          />
        ) : null}
        <div className="nv-series-hero-reading-scrim absolute inset-0" />
        <div className="nv-series-hero-edge-scrim absolute inset-0" />
      </div>

      <div className="nv-detail-hero-inner nv-series-hero-inner relative mx-auto grid w-full max-w-[var(--nv-content-max)] items-center gap-6 px-[var(--nv-page-gutter)] sm:grid-cols-[11rem_minmax(0,1fr)] lg:grid-cols-[12rem_minmax(0,1fr)] lg:gap-8">
        <div className="hidden sm:block">
          <MediaArtwork
            src={series.poster_path ? streamApi.getSeriesPosterUrl(series.id, posterVersion) : null}
            alt={series.title}
            ratio="poster"
            loading="eager"
            fallback={<Tv size={32} aria-hidden="true" />}
            className="nv-detail-poster nv-series-poster shadow-[var(--nv-shadow-card)]"
          />
        </div>

        <HeroContent
          compact
          className="nv-series-hero-content"
          badges={(
            <>
              <Tag>剧集</Tag>
              {series.rating > 0 && <Tag tone="rating">★ {series.rating.toFixed(1)}</Tag>}
              {series.year > 0 && <Tag>{series.year}</Tag>}
              <Tag>{series.season_count} 季 · {series.episode_count} 集</Tag>
            </>
          )}
          title={series.title}
          subtitle={series.orig_title && series.orig_title !== series.title ? series.orig_title : undefined}
          meta={genres.slice(0, 4).map((genre) => (
            <Link key={genre} to={`/search?q=${encodeURIComponent(genre)}`} className="hover:text-[var(--nv-text-primary)]">
              {genre}
            </Link>
          ))}
          overview={series.overview || undefined}
          overviewToggle={isLongOverview ? {
            expanded: overviewExpanded,
            onToggle: () => setOverviewExpanded((value) => !value),
            expandLabel: '展开全部',
            collapseLabel: '收起',
          } : undefined}
          actions={actions}
        />
      </div>
    </section>
  )
}

function MenuItem({ icon, label, onClick, danger = false }: { icon: ReactNode; label: string; onClick: () => void; danger?: boolean }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`nv-menu-item ${danger ? '!text-[var(--nv-status-danger)]' : ''}`}
      role="menuitem"
    >
      {icon}
      <span>{label}</span>
    </button>
  )
}
