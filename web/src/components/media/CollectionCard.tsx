import { ChevronRight, Layers } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
import clsx from 'clsx'
import { streamApi } from '@/api'
import { useTranslation } from '@/i18n'
import { getCollectionOriginLabel, getCollectionTitle } from '@/utils/mediaDetailTitle'
import type { MovieCollection } from '@/types'
import { Button, Tag } from '@/components/design-system'
import { MediaArtwork } from '@/ui'
import MediaGenreTags from './MediaGenreTags'

interface CollectionCardProps {
  collection: MovieCollection
  libraryId?: string
  libraryPage?: number
  browseReturn?: string
  libraryReturn?: string
  sourceLabel?: string
  variant?: 'grid' | 'list' | 'poster'
  className?: string
}

export default function CollectionCard({ collection, variant = 'grid', className, libraryId, libraryPage = 1, browseReturn, libraryReturn, sourceLabel }: CollectionCardProps) {
  const { locale } = useTranslation()
  const collectionTitle = getCollectionTitle(collection, locale)
  const params = new URLSearchParams()
  if (libraryId) {
    params.set('library_id', libraryId)
    if (libraryPage > 1) params.set('collection_page', String(libraryPage))
  }
  if (browseReturn) params.set('browse_return', browseReturn)
  if (libraryReturn) params.set('library_return', libraryReturn)
  const detailTo = `/collections/${collection.id}${params.size ? `?${params}` : ''}`
  const poster = collection.poster_path ? streamApi.getCollectionPosterUrl(collection.id, undefined, libraryId) : null
  if (variant === 'list') return <CollectionListCard collection={collection} collectionTitle={collectionTitle} detailTo={detailTo} poster={poster} sourceLabel={sourceLabel} />
  if (variant === 'poster') return (
    <Link to={detailTo} className="nv-browse-poster-card block min-w-0" aria-label={collectionTitle}>
      <MediaArtwork src={poster} alt="" ratio="poster" className="nv-browser-poster-artwork"
        fallback={<Layers size={22} aria-hidden="true" />}>
        <Tag tone="quality" className="absolute right-2 top-2 z-30">{collection.media_count} 部</Tag>
      </MediaArtwork>
      <p className="mt-1.5 truncate text-[11px] font-medium text-[var(--nv-text-primary)]" title={collectionTitle}>{collectionTitle}</p>
      {sourceLabel && <p className="mt-0.5 truncate text-[11px] text-[var(--nv-text-secondary)]" title={sourceLabel}>{sourceLabel}</p>}
    </Link>
  )
  return <CollectionGridCard collection={collection} collectionTitle={collectionTitle} detailTo={detailTo} poster={poster} className={className} sourceLabel={sourceLabel} />
}

type CollectionCardViewProps = { collection: MovieCollection; collectionTitle: string; detailTo: string; poster: string | null; sourceLabel?: string }

function CollectionGridCard({ collection, collectionTitle, detailTo, poster, className, sourceLabel }: CollectionCardViewProps & { className?: string }) {
  const navigate = useNavigate()
  const originLabel = collection.auto_matched ? getCollectionOriginLabel(collection) : ''

  return (
    <article className={clsx('nv-media-card group', className)}>
      <MediaArtwork
        src={poster}
        alt={collectionTitle}
        ratio="poster"
        className="nv-media-card-poster"
        imageClassName="nv-media-card-image"
        fallback={(
          <div className="flex flex-col items-center justify-center gap-2 text-[var(--nv-text-tertiary)]">
            <Layers size={24} aria-hidden="true" />
            <span className="text-[10px]">暂无海报</span>
          </div>
        )}
      >
        <Link
          to={detailTo}
          className="absolute inset-0 z-10 rounded-[inherit]"
          aria-label={`查看合集 ${collectionTitle}`}
        />

        <div className="nv-media-card-overlay z-20 pointer-events-none">
          <Button
            variant="primary"
            size="sm"
            iconOnly
            className="nv-media-card-play pointer-events-auto"
            onClick={() => navigate(detailTo)}
            aria-label={`查看合集 ${collectionTitle}`}
            title="查看合集"
          >
            <Layers size={16} aria-hidden="true" />
          </Button>
        </div>

        {originLabel && (
          <Tag tone="quality" className="nv-media-card-badge absolute left-2 top-2 z-30">
            {originLabel}
          </Tag>
        )}
        <Tag tone="quality" className="nv-media-card-badge absolute right-2 top-2 z-30">
          {collection.media_count} 部
        </Tag>
      </MediaArtwork>

      <div className="pb-1 pt-2">
        <Link to={detailTo} className="nv-media-card-title" title={collectionTitle}>
          {collectionTitle}
        </Link>
        <div className="nv-media-card-meta mt-1 flex min-w-0 items-center gap-1.5 overflow-hidden">
          {collection.year_range && <span className="shrink-0">{collection.year_range}</span>}
          {collection.year_range && <span aria-hidden="true">·</span>}
          <span className="shrink-0">{collection.media_count} 部电影</span>
          {collection.file_count != null && collection.file_count > collection.media_count && (
            <>
              <span aria-hidden="true">·</span>
              <span className="shrink-0">{collection.file_count} 文件</span>
            </>
          )}
        </div>
        {sourceLabel && <p className="mt-0.5 truncate text-[11px] text-[var(--nv-text-secondary)]" title={sourceLabel}>{sourceLabel}</p>}
      </div>
    </article>
  )
}

function CollectionListCard({ collection, collectionTitle, detailTo, poster, sourceLabel }: CollectionCardViewProps) {
  const originLabel = getCollectionOriginLabel(collection)
  return (
    <article className="nv-collection-list-card nv-browser-result-row relative flex min-w-0 items-center gap-3">
      <Link to={detailTo} aria-label={collectionTitle}
        className="absolute inset-0 z-10 rounded-[var(--nv-radius-control)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--nv-action-primary)]" />
      <MediaArtwork
        src={poster}
        alt=""
        ratio="poster"
        className="h-16 w-11 shrink-0 rounded-[9px]"
        fallback={<Layers size={15} aria-hidden="true" />}
      />

      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <h3 className="min-w-0 truncate text-xs font-medium text-[var(--nv-text-primary)]" title={collectionTitle}>{collectionTitle}</h3>
          {originLabel && <Tag className="shrink-0">{originLabel}</Tag>}
        </div>
        <div className="mt-1 flex flex-wrap items-center gap-x-2 text-[10px] text-[var(--nv-text-tertiary)]">
          {collection.year_range && <span>{collection.year_range}</span>}
          <span>{collection.media_count} 部电影</span>
          {sourceLabel && <span className="max-w-full truncate" title={sourceLabel}>{sourceLabel}</span>}
          {collection.file_count != null && collection.file_count > collection.media_count && (
            <span>{collection.file_count} 文件</span>
          )}
        </div>
        <MediaGenreTags genres={collection.genres ?? []} className="relative z-20 pointer-events-none" />
      </div>

      <ChevronRight
        size={15}
        className="nv-collection-list-chevron shrink-0 text-[var(--nv-text-tertiary)]"
        aria-hidden="true"
      />
    </article>
  )
}
